package engine_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

type post struct {
	repo   string
	number int
	body   string
}

const (
	claimHeld   = 2 * time.Minute
	longestPost = 60000
)

func recordPosts(e *engine.Engine) *[]post {
	posts := &[]post{}
	fakeForge(e).CommentFunc = func(_ context.Context, repo forge.RepoRef, number int, body string) error {
		*posts = append(*posts, post{repo.String(), number, body})
		return nil
	}
	return posts
}

func TestDeliverPostsOnceOnTheIssue(t *testing.T) {
	e := newEngine(t)
	posts := recordPosts(e)
	job := newIssueJob(t, e)
	for range 2 {
		if err := e.Deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(*posts) != 1 || (*posts)[0] != (post{"owner/repo", 3, forge.Mark("Working on this as job " + job.ID + ".")}) {
		t.Fatalf("posts = %+v", *posts)
	}
	if rows := messageRows(t, e, job.ID); len(rows) != 1 || rows[0].DeliveredAt == nil || rows[0].Attempts != 0 {
		t.Fatalf("rows = %+v", rows)
	}
}

func messageRows(t *testing.T, e *engine.Engine, jobID string) []record.Delivery {
	t.Helper()
	rows, err := storeOf(e).Deliveries(t.Context(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	var messages []record.Delivery
	for _, row := range rows {
		if row.Kind == record.DeliverMessage {
			messages = append(messages, row)
		}
	}
	return messages
}

func TestDeliverDoesNotPostToPRWhenThereIsNoIssue(t *testing.T) {
	e := newEngine(t)
	withPR(e)
	posts := recordPosts(e)
	job := newJob(t, e, record.NewJob{Source: "run"})
	request := assignRun(t, e)
	complete(t, e, request.RunID, runnerv1.Completion{State: string(runs.Failed), Error: "exit 1"})
	if err := e.Deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(*posts) != 0 {
		t.Fatalf("posts = %+v, want none for non-issue job", *posts)
	}
	if message := lastMessage(t, e, job.ID); message != "The run ended without a report: exit 1" {
		t.Fatalf("message = %q", message)
	}
	if got, _ := e.Store.Job(t.Context(), job.ID); got.PRNumber != 42 {
		t.Fatalf("job = %+v", got)
	}
}

func TestDeliverContinuesPastAFailure(t *testing.T) {
	e := newEngine(t)
	first := newIssueJob(t, e)
	second := newJob(t, e, record.NewJob{Source: "github", IssueNumber: 4, Title: "T", Body: "B", SourceKey: "github:comment:2"})
	posted := []int{}
	fakeForge(e).CommentFunc = func(_ context.Context, _ forge.RepoRef, number int, _ string) error {
		if number == 3 {
			return errors.New("issue is locked")
		}
		posted = append(posted, number)
		return nil
	}
	deliver(t, e)
	if len(posted) != 1 || posted[0] != 4 {
		t.Fatalf("posted = %v", posted)
	}
	failed, sent := messageRows(t, e, first.ID)[0], messageRows(t, e, second.ID)[0]
	if failed.DeliveredAt != nil || failed.Attempts != 1 || !strings.Contains(failed.LastError, "issue is locked") || sent.DeliveredAt == nil {
		t.Fatalf("failed = %+v, sent = %+v", failed, sent)
	}
}

func TestARowIsSentOnlyWhileItsClaimOutlastsTheSend(t *testing.T) {
	e := newEngine(t)
	newIssueJob(t, e)
	waiting := newJob(t, e, record.NewJob{Source: "github", IssueNumber: 4, Title: "T", Body: "B", SourceKey: "github:comment:2"})
	claimed := time.Now().Add(time.Minute)
	var now atomic.Pointer[time.Time]
	now.Store(&claimed)
	storeOf(e).SetClock(func() time.Time { return *now.Load() })
	var posted []int
	fakeForge(e).CommentFunc = func(_ context.Context, _ forge.RepoRef, number int, _ string) error {
		posted = append(posted, number)
		if len(posted) == 1 {
			later := now.Load().Add(time.Minute)
			now.Store(&later)
			return errors.New("timed out")
		}
		return nil
	}

	deliver(t, e)
	if !slices.Equal(posted, []int{3}) {
		t.Fatalf("posted to issues %v, want only 3: the claim on issue 4's row runs out before its send would", posted)
	}
	if row := messageRows(t, e, waiting.ID)[0]; row.DeliveredAt != nil || row.Attempts != 0 {
		t.Fatalf("row = %+v, want it untouched", row)
	}

	expired := claimed.Add(claimHeld)
	now.Store(&expired)
	deliver(t, e)
	if !slices.Equal(posted, []int{3, 3, 4}) {
		t.Fatalf("posted to issues %v, want 3 again and then 4 once the claim ran out", posted)
	}
	if row := messageRows(t, e, waiting.ID)[0]; row.DeliveredAt == nil {
		t.Fatalf("row = %+v, want it delivered", row)
	}
}

func TestADeliveryThatFailsTwiceIsDeliveredOnTheThirdAttempt(t *testing.T) {
	e := newEngine(t)
	job := newIssueJob(t, e)
	var attempts []time.Time
	failures := []error{errors.New("down"), errors.New("still down"), nil}
	now := time.Now().Add(time.Minute)
	storeOf(e).SetClock(func() time.Time { return now })
	fakeForge(e).CommentFunc = func(context.Context, forge.RepoRef, int, string) error {
		attempts = append(attempts, now)
		failure := failures[len(attempts)-1]
		return failure
	}

	deliver(t, e)
	row := messageRows(t, e, job.ID)[0]
	if row.Attempts != 1 || row.LastError != "down" || !row.NextAttemptAt.Equal(now.Add(time.Second)) || row.DeliveredAt != nil {
		t.Fatalf("after the first failure: %+v", row)
	}
	deliver(t, e)
	if len(attempts) != 1 {
		t.Fatalf("attempts = %d, want 1: the retry is not due", len(attempts))
	}

	now = row.NextAttemptAt
	deliver(t, e)
	row = messageRows(t, e, job.ID)[0]
	if row.Attempts != 2 || row.LastError != "still down" || !row.NextAttemptAt.Equal(now.Add(2*time.Second)) || row.DeliveredAt != nil {
		t.Fatalf("after the second failure: %+v", row)
	}

	now = row.NextAttemptAt
	deliver(t, e)
	row = messageRows(t, e, job.ID)[0]
	if len(attempts) != 3 || row.DeliveredAt == nil || row.Attempts != 2 || row.LastError != "" {
		t.Fatalf("after the third attempt: attempts = %d, row = %+v", len(attempts), row)
	}
	now = now.Add(24 * time.Hour)
	deliver(t, e)
	if len(attempts) != 3 {
		t.Fatalf("a delivered row was sent again: %d attempts", len(attempts))
	}
}

func TestDeliverTruncatesLongMessages(t *testing.T) {
	e := newEngine(t)
	posts := recordPosts(e)
	job := newIssueJob(t, e)
	if err := e.Store.CannotRun(t.Context(), job, strings.Repeat("é", longestPost)); err != nil {
		t.Fatal(err)
	}
	if err := e.Deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	body := (*posts)[1].body
	if len(body) > longestPost+40 || !strings.HasSuffix(body, "[truncated]\n\n"+forge.Marker) || !strings.HasPrefix(body, "é") {
		t.Fatalf("length = %d", len(body))
	}
}

func TestATruncatedMessageLeavesNoCodeOpen(t *testing.T) {
	const code = "`@octocat ![x](evil.example)`"
	e := newEngine(t)
	posts := recordPosts(e)
	for inside := 1; inside < len(code); inside++ {
		job := newJob(t, e, record.NewJob{Source: "github", IssueNumber: inside, SourceKey: fmt.Sprintf("github:comment:%d", inside)})
		reason := strings.Repeat("a", longestPost-inside) + code + strings.Repeat(" b", 20)
		if err := e.Store.CannotRun(t.Context(), job, reason); err != nil {
			t.Fatal(err)
		}
		deliver(t, e)
		body := (*posts)[len(*posts)-1].body
		if kept, _, cut := strings.Cut(body, "\n[truncated]"); !cut || strings.Trim(kept, "a") != "" {
			t.Fatalf("a cut after %d characters of the code gives a comment that ends with %q", inside, body[len(body)-100:])
		}
	}
}

// outsideBlocks gives the lines of a Markdown text that are in no fenced block, and whether the last block stays open.
func outsideBlocks(text string) (outside string, open bool) {
	fence := ""
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		run := trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:min(1, len(trimmed))]))]
		isFence := len(line)-len(trimmed) <= 3 && len(run) >= 3 && strings.ContainsAny(run, "`~")
		after := strings.TrimSpace(trimmed[len(run):])
		switch {
		case fence == "" && isFence && (run[0] == '~' || !strings.Contains(after, "`")):
			fence = run
		case fence == "":
			outside += line + "\n"
		case isFence && run[0] == fence[0] && len(run) >= len(fence) && after == "":
			fence = ""
		}
	}
	return outside, fence != ""
}

func TestAShortenedMessageKeepsTheStartOfABlockOfCode(t *testing.T) {
	const longestReason = 500
	for to, limit := range map[string]int{"a tracker": longestReason, "a pull request": longestPost} {
		for how, block := range map[string]struct{ fence, inside string }{
			"backticks":                      {"```", "~~~\n"},
			"tildes with backticks inside":   {"~~~", "```\n"},
			"a longer fence with short ones": {"`````", "```\n````\n~~~\n"},
		} {
			t.Run(to+", "+how, func(t *testing.T) {
				e := newEngine(t)
				posts := recordPosts(e)
				linear := &recordingTracker{name: "linear"}
				source := "github"
				if to == "a tracker" {
					source = "linear"
					withTrackers(e, linear)
				}
				hostile := block.inside + "@octocat ![x](evil.example)\n"
				for shift := range len(hostile) + 1 {
					start := block.fence + "\nThe first line.\n"
					text := start + strings.Repeat("a", limit-len(start)-len(hostile)-20+shift) + "\n" + hostile + strings.Repeat("The rest.\n", 20) + block.fence
					number := shift + 1
					job := newJob(t, e, record.NewJob{Source: source, Origin: source, IssueNumber: number, SourceKey: fmt.Sprintf("%s:%d", source, number)})
					if err := e.Store.CannotRun(t.Context(), job, text); err != nil {
						t.Fatal(err)
					}
					deliver(t, e)
					var got, message string
					if to == "a tracker" {
						calls := linear.made()
						last := calls[len(calls)-1]
						if last.method != "fail" || last.issue != fmt.Sprint(number) {
							t.Fatalf("the last call is %q for the issue %s, want the reason for the issue %d", last.method, last.issue, number)
						}
						got, message = last.text, last.text
					} else {
						last := (*posts)[len(*posts)-1]
						if last.number != number {
							t.Fatalf("the last post is on the issue %d, want one on the issue %d", last.number, number)
						}
						got = last.body
						message, _, _ = strings.Cut(got, "\n[truncated]")
					}
					if !strings.HasPrefix(got, start) {
						t.Fatalf("the message starts with %.60q, want the start of its block", got)
					}
					if size := utf8.RuneCountInString(message); size > limit {
						t.Fatalf("the message has %d characters, want at most %d", size, limit)
					}
					if outside, open := outsideBlocks(got); open || strings.Contains(outside, "octocat") || strings.Contains(outside, "evil") {
						t.Fatalf("the block stays open: %t, and outside of it is %q", open, outside)
					}
				}
			})
		}
	}
}

func TestDeliverDropsPermanent4xxErrorsAfterLoggingOnce(t *testing.T) {
	for name, postErr := range map[string]error{
		"403 forbidden": forge.Classify(forge.Permanent, errors.New("gh: Issue is locked (HTTP 403)")),
		"404 not found": forge.Classify(forge.NotFound, errors.New("gh: Not Found (HTTP 404)")),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEngine(t)
			var log bytes.Buffer
			e.Log = &log
			job := newIssueJob(t, e)
			attempts := 0
			fakeForge(e).CommentFunc = func(context.Context, forge.RepoRef, int, string) error {
				attempts++
				return postErr
			}
			if err := e.Deliver(t.Context()); err != nil {
				t.Fatalf("first Deliver error = %v, want nil for dropped permanent 4xx", err)
			}
			if err := e.Deliver(t.Context()); err != nil {
				t.Fatalf("second Deliver error = %v", err)
			}
			if attempts != 1 {
				t.Fatalf("attempts = %d, want 1 (must not retry permanent 4xx)", attempts)
			}
			row := messageRows(t, e, job.ID)[0]
			if row.DeliveredAt == nil || row.LastError != postErr.Error() {
				t.Fatalf("row = %+v, want it dropped with %q kept", row, postErr)
			}
			if strings.Count(log.String(), "drop message") != 1 || !strings.Contains(log.String(), job.ID) {
				t.Fatalf("log = %q, want one line that drops the message of %s", log.String(), job.ID)
			}
		})
	}
}

func TestDeliverStillRetriesTransientAndRateLimitErrors(t *testing.T) {
	for name, postErr := range map[string]error{
		"429 too many requests": forge.Classify(forge.RateLimited, errors.New("gh: Too Many Requests (HTTP 429)")),
		"502 bad gateway":       forge.Classify(forge.Transient, errors.New("gh: Bad Gateway (HTTP 502)")),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEngine(t)
			job := newIssueJob(t, e)
			attempts := 0
			now := time.Now()
			storeOf(e).SetClock(func() time.Time { return now })
			fakeForge(e).CommentFunc = func(context.Context, forge.RepoRef, int, string) error {
				attempts++
				return postErr
			}
			deliver(t, e)
			now = now.Add(time.Second)
			deliver(t, e)
			if attempts != 2 {
				t.Fatalf("attempts = %d, want 2", attempts)
			}
			if row := messageRows(t, e, job.ID)[0]; row.DeliveredAt != nil || row.Attempts != 2 {
				t.Fatalf("transient failure was wrongly ended: %+v", row)
			}
		})
	}
}

func TestDeliverDropsMessagesForARepositoryNoForgeServes(t *testing.T) {
	e := newEngine(t)
	var log bytes.Buffer
	e.Log = &log
	posts := recordPosts(e)
	job := newJob(t, e, record.NewJob{Source: "github", Repo: "codeberg.org/owner/repo", IssueNumber: 3, SourceKey: "github:comment:codeberg"})
	deliver(t, e)
	if len(*posts) != 0 || !strings.Contains(log.String(), "codeberg.org/owner/repo") {
		t.Fatalf("posts = %+v, log = %q", *posts, log.String())
	}
	if row := messageRows(t, e, job.ID)[0]; row.DeliveredAt == nil || !strings.Contains(row.LastError, "codeberg.org/owner/repo") {
		t.Fatalf("row = %+v, want it dropped", row)
	}
}
