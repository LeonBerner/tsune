package github

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/forge/github/internal/ghclient"
)

var repo = forge.RepoRef{Host: forge.GitHubHost, Owner: "owner", Name: "repo"}

func TestMergeStateMapsEveryMergeStateStatus(t *testing.T) {
	for status, want := range map[string]forge.MergeState{
		"CLEAN":     forge.MergeReady,
		"HAS_HOOKS": forge.MergeReady,
		"UNSTABLE":  forge.MergeReady,
		"BEHIND":    forge.MergeBehind,
		"DIRTY":     forge.MergeConflicting,
		"UNKNOWN":   forge.MergeUnknown,
		"BLOCKED":   forge.MergeBlocked,
		"DRAFT":     forge.MergeBlocked,
		"":          forge.MergeBlocked,
		"NEW_VALUE": forge.MergeBlocked,
	} {
		if got := mergeState(status); got != want {
			t.Errorf("mergeState(%q) = %q, want %q", status, got, want)
		}
	}
}

func TestCheckStateMapsEveryBucket(t *testing.T) {
	for bucket, want := range map[string]forge.CheckState{
		"pass":     forge.CheckPass,
		"fail":     forge.CheckFail,
		"pending":  forge.CheckPending,
		"skipping": forge.CheckSkipped,
		"cancel":   forge.CheckCancelled,
		"":         forge.CheckSkipped,
	} {
		if got := checkState(bucket); got != want {
			t.Errorf("checkState(%q) = %q, want %q", bucket, got, want)
		}
	}
}

func TestPRStateMapsEveryState(t *testing.T) {
	for state, want := range map[string]forge.PRState{
		"OPEN":   forge.PROpen,
		"CLOSED": forge.PRClosed,
		"MERGED": forge.PRMerged,
	} {
		if got := prState(state); got != want {
			t.Errorf("prState(%q) = %q, want %q", state, got, want)
		}
	}
}

func TestClassifyGivesEveryGHFailureANeutralKind(t *testing.T) {
	for name, test := range map[string]struct {
		err  error
		kind forge.ErrorKind
	}{
		"429":            {&ghclient.Error{Kind: ghclient.ErrorRateLimit, Detail: "gh: Too Many Requests (HTTP 429)"}, forge.RateLimited},
		"403 rate limit": {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: API rate limit exceeded (HTTP 403)"}, forge.RateLimited},
		"404":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Not Found (HTTP 404)"}, forge.NotFound},
		"timeout":        {&ghclient.Error{Kind: ghclient.ErrorTimeout, Detail: "signal: killed"}, forge.Transient},
		"401":            {&ghclient.Error{Kind: ghclient.ErrorAuth, Detail: "gh: Bad credentials (HTTP 401)"}, forge.Transient},
		"408":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Request Timeout (HTTP 408)"}, forge.Transient},
		"502":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Bad Gateway (HTTP 502)"}, forge.Transient},
		"network":        {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "error connecting to api.github.com"}, forge.Transient},
		"400":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Bad Request (HTTP 400)"}, forge.Permanent},
		"403":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Issue is locked (HTTP 403)"}, forge.Permanent},
		"410":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Gone (HTTP 410)"}, forge.Permanent},
		"422":            {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "gh: Validation Failed (HTTP 422)"}, forge.Permanent},
		"no status":      {&ghclient.Error{Kind: ghclient.ErrorCommand, Detail: "something odd"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := classify(test.err)
			if kind := forge.KindOf(got); kind != test.kind {
				t.Fatalf("kind = %q, want %q", kind, test.kind)
			}
			if got.Error() != test.err.Error() {
				t.Fatalf("message = %q, want %q", got.Error(), test.err.Error())
			}
			if !errors.Is(got, test.err) {
				t.Fatal("classified error does not wrap the gh error")
			}
		})
	}
	if classify(nil) != nil {
		t.Fatal("classify(nil) is not nil")
	}
}

func TestRefusalKeepsTransientErrorsAndReadsAsGitHubsAnswer(t *testing.T) {
	if got := refusal(nil); got != nil {
		t.Fatalf("refusal(nil) = %v", got)
	}
	timeout := &ghclient.Error{Kind: ghclient.ErrorTimeout, Operation: "merge pull request", Detail: "signal: killed"}
	if got := refusal(timeout); !forge.IsTransient(got) || !errors.Is(got, timeout) {
		t.Fatalf("timeout = %T (%v), want a transient error wrapping it", got, got)
	}
	rateLimit := &ghclient.Error{Kind: ghclient.ErrorRateLimit, Operation: "merge pull request", Detail: "API rate limit exceeded (HTTP 403)"}
	if got := refusal(rateLimit); !forge.IsTransient(got) || forge.KindOf(got) != forge.RateLimited {
		t.Fatalf("rate limit = %T (%v), want a transient rate limit", got, got)
	}
	refused := &ghclient.Error{Kind: ghclient.ErrorCommand, Operation: "merge pull request", Detail: "Required review is missing"}
	if got := refusal(refused); forge.IsTransient(got) || got.Error() != "Required review is missing" {
		t.Fatalf("refusal = %T (%q), want GitHub's message alone", got, got)
	}
	conflict := &ghclient.Error{Kind: ghclient.ErrorCommand, Operation: "update branch", Detail: "merge conflict between base and head (HTTP 422)"}
	if got := refusal(conflict); !forge.IsConflict(got) || got.Error() != "merge conflict between base and head (HTTP 422)" {
		t.Fatalf("conflict = %v (kind %q), want a conflict with GitHub's message", got, forge.KindOf(got))
	}
}

func TestFindPRReadsMergedAndClosedPullRequests(t *testing.T) {
	github := fakegh.Install(t, "bot")
	f := New(nil)
	if found, err := f.FindPR(t.Context(), repo, "tsune/j_1", ""); err != nil || found != nil {
		t.Fatalf("no PR: %+v, %v", found, err)
	}
	github.SetBranchPRs("tsune/j_1", []map[string]any{
		{"number": 4, "state": "MERGED", "isCrossRepository": false, "mergedAt": "2026-11-20T10:30:00Z", "createdAt": "2026-11-20T09:00:00Z", "updatedAt": "2026-11-20T10:31:00Z", "mergeCommit": map[string]any{"oid": "deadbeef"}},
	})
	found, err := f.FindPR(t.Context(), repo, "tsune/j_1", "")
	if err != nil || found == nil || !found.Merged || found.Closed || found.MergeSHA != "deadbeef" || found.ChangedAt.IsZero() || found.OpenedAt.IsZero() || !found.UpdatedAt.Equal(time.Date(2026, 11, 20, 10, 31, 0, 0, time.UTC)) {
		t.Fatalf("merged: %+v, %v", found, err)
	}
	github.SetBranchPRs("tsune/j_1", []map[string]any{
		{"number": 5, "state": "CLOSED", "isCrossRepository": false, "closedAt": "2026-11-20T10:30:00Z"},
	})
	found, err = f.FindPR(t.Context(), repo, "tsune/j_1", "")
	if err != nil || found == nil || !found.Closed || found.Merged || found.ChangedAt.IsZero() {
		t.Fatalf("closed: %+v, %v", found, err)
	}
}

func TestPullRequestAndChecksAreNeutral(t *testing.T) {
	github := fakegh.Install(t, "bot")
	github.SetBranchPR("tsune/j_1", 7, "OPEN", false)
	github.SetChecks([]map[string]string{{"name": "lint", "bucket": "fail", "link": "https://ci.example.test/2"}})
	f := New(nil)
	pr, err := f.PullRequest(t.Context(), repo, 7)
	if err != nil {
		t.Fatal(err)
	}
	if pr != (forge.PullRequest{Number: 7, URL: "https://github.com/owner/repo/pull/7", State: forge.PROpen, MergeState: forge.MergeReady, HeadSHA: "fakehead"}) {
		t.Fatalf("pull request = %+v", pr)
	}
	checks, err := f.Checks(t.Context(), repo, 7)
	if err != nil || len(checks) != 1 || checks[0] != (forge.Check{Name: "lint", State: forge.CheckFail, Link: "https://ci.example.test/2"}) {
		t.Fatalf("checks = %+v, %v", checks, err)
	}
}

func TestIssueReadsAnIssueAndAMissingOneIsNotFound(t *testing.T) {
	github := fakegh.Install(t, "bot")
	github.SetIssue(3, "Fix it", "Please")
	github.RemoveIssue(4)
	f := New(nil)
	if issue, err := f.Issue(t.Context(), repo, 3); err != nil || issue != (forge.Issue{Title: "Fix it", Body: "Please"}) {
		t.Fatalf("issue = %+v, %v", issue, err)
	}
	if _, err := f.Issue(t.Context(), repo, 4); !forge.IsNotFound(err) {
		t.Fatalf("missing issue: %v, want not found", err)
	}
}

func TestReviewCommentsOfADismissedOrUnknownReviewTakeNoSide(t *testing.T) {
	github := fakegh.Install(t, "bot")
	alice := map[string]any{"id": 5, "login": "alice", "type": "User"}
	github.SetReviews(7, map[string]any{"id": 1, "user": alice, "state": "DISMISSED", "body": "No.", "submitted_at": "2026-11-20T10:00:00Z"})
	github.SetReviewComments(7,
		map[string]any{"id": 2, "pull_request_review_id": 1, "user": alice, "body": "Rename it.", "path": "main.go", "created_at": "2026-11-20T10:00:00Z"},
		map[string]any{"id": 3, "pull_request_review_id": nil, "user": alice, "body": "An old one.", "path": "main.go", "created_at": "2026-11-20T10:01:00Z"},
	)
	comments, err := New(nil).ReviewComments(t.Context(), repo, 7)
	if err != nil || len(comments) != 3 {
		t.Fatalf("comments = %+v, %v", comments, err)
	}
	for _, comment := range comments {
		if comment.Review != forge.ReviewCommented || !comment.PostedAt.Equal(comment.At) {
			t.Errorf("comment %s is in a review that %s, posted %s; want commented, posted %s", comment.ID, comment.Review, comment.PostedAt, comment.At)
		}
	}
}

func TestReviewCommentsAndCommitsClassifyFailures(t *testing.T) {
	github := fakegh.Install(t, "bot")
	github.FailOn("pulls/7/comments", "gh: Not Found (HTTP 404)")
	if _, err := New(nil).ReviewComments(t.Context(), repo, 7); !forge.IsNotFound(err) {
		t.Fatalf("ReviewComments: %v, want not found", err)
	}
	github.FailOn("pulls/7/commits", "gh: Server Error (HTTP 502)")
	if _, err := New(nil).PullCommits(t.Context(), repo, 7); !forge.IsTransient(err) {
		t.Fatalf("PullCommits: %v, want transient", err)
	}
}

func TestWithoutAnAppRunsUseTheRunnersCredentials(t *testing.T) {
	f := New(nil)
	if _, err := f.StepToken(t.Context(), repo, forge.ScopeJob); !errors.Is(err, forge.ErrNoStepToken) {
		t.Fatalf("StepToken = %v, want ErrNoStepToken", err)
	}
	if _, err := f.Identity(t.Context()); !errors.Is(err, forge.ErrNoIdentity) {
		t.Fatalf("Identity = %v, want ErrNoIdentity", err)
	}
}

func TestURLs(t *testing.T) {
	f := New(nil)
	if got := f.PRURL(repo, 42); got != "https://github.com/owner/repo/pull/42" {
		t.Fatalf("PR URL = %q", got)
	}
	if got := f.IssueURL(repo, 7); got != "https://github.com/owner/repo/issues/7" {
		t.Fatalf("issue URL = %q", got)
	}
}

func TestPermissionAsksGitHubWhetherItChanged(t *testing.T) {
	github := fakegh.Install(t, "bot")
	github.SetAccount(5, "alice")
	github.SetPermission(5, "write")
	f, now := New(nil), time.Now()
	f.permissions.Now = func() time.Time { return now }
	want := func(want forge.Permission, calls int) {
		t.Helper()
		got, err := f.Permission(t.Context(), repo, forge.Account{ID: "5", Login: "alice"})
		if err != nil || got != want || len(github.Calls()) != calls {
			t.Fatalf("Permission = %q, %v after %q; want %q after %d calls", got, err, github.Calls(), want, calls)
		}
	}
	want(forge.PermissionWrite, 1)
	want(forge.PermissionWrite, 1)
	now = now.Add(time.Minute)
	want(forge.PermissionWrite, 2)
	if last := github.Calls()[1]; !strings.Contains(last, "If-None-Match: W/") {
		t.Fatalf("the second question has no ETag: %s", last)
	}
	github.SetPermission(5, "none")
	now = now.Add(time.Minute)
	want(forge.PermissionNone, 3)
}

func TestReadsSkipsThePermissionOnAPublicRepository(t *testing.T) {
	for _, private := range []bool{false, true} {
		github := fakegh.Install(t, "bot")
		github.SetRepository(map[string]any{"private": private})
		github.SetAccount(5, "alice")
		f := New(nil)
		if may, err := f.Reads(t.Context(), repo, forge.Account{ID: "5", Login: "alice"}); err != nil || may == private {
			t.Fatalf("Reads with private %v = %v, %v", private, may, err)
		}
		if asked := strings.Contains(strings.Join(github.Calls(), " "), "/permission"); asked != private {
			t.Fatalf("private %v: calls = %q", private, github.Calls())
		}
		if may, err := f.Reads(t.Context(), repo, forge.Account{ID: "6", Login: "gone"}); err != nil || may {
			t.Fatalf("Reads of an account GitHub does not have = %v, %v; want no", may, err)
		}
	}
}

func TestRequiredChecksComeFromTheBranchProtectionAndTheRulesets(t *testing.T) {
	setUp := func(t *testing.T) *fakegh.GitHub {
		github := fakegh.Install(t, "tsune-bot")
		github.SetBranchPR("tsune/one", 7, "OPEN", false)
		github.SetRequiredRules([]string{"build", "lint"}, []string{"docs", "build"})
		return github
	}
	reads := func(t *testing.T, want ...string) {
		t.Helper()
		required, err := New(nil).RequiredChecks(t.Context(), repo, 7)
		var names []string
		for _, check := range required {
			names = append(names, check.Name)
		}
		if err != nil || !slices.Equal(names, want) {
			t.Fatalf("required = %q, %v; want %q", names, err, want)
		}
	}
	setUp(t)
	reads(t, "docs", "build", "lint")
	setUp(t).FailOn("rules/branches", "gh: Upgrade to GitHub Pro (HTTP 403)")
	reads(t, "build", "lint")
	for _, call := range []string{"pr view", "repo/branches/main", "rules/branches"} {
		setUp(t).FailOn(call, "gh: Server Error (HTTP 502)")
		if required, err := New(nil).RequiredChecks(t.Context(), repo, 7); !forge.IsTransient(err) {
			t.Errorf("with %s failing, required = %+v, err = %v; want a transient error", call, required, err)
		}
	}
}

// historyOf gives the commits of a remote, one on top of the other. The base branch is at the first.
func historyOf(t *testing.T, github *fakegh.GitHub, commits ...map[string]string) (remote string, shas []string) {
	t.Helper()
	remote = filepath.Join(t.TempDir(), "origin.git")
	work := t.TempDir()
	forgetest.Git(t, work, "init", "--quiet", "--bare", remote)
	forgetest.Git(t, work, "init", "--quiet")
	for _, files := range commits {
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		forgetest.Git(t, work, "add", "--all")
		forgetest.Git(t, work, "commit", "--quiet", "-m", "change")
		shas = append(shas, forgetest.Git(t, work, "rev-parse", "HEAD"))
	}
	forgetest.Git(t, work, "push", "--quiet", remote, shas[0]+":refs/heads/main", "HEAD:refs/heads/tsune/j_1")
	github.SetRemote(remote)
	github.SetBranchPR("tsune/j_1", 7, "OPEN", false)
	return remote, shas
}

func TestAComparisonNamesTheCommitOfTheBaseBranch(t *testing.T) {
	github := fakegh.Install(t, "bot")
	_, history := historyOf(t, github, map[string]string{"a": "1"}, map[string]string{"a": "2"}, map[string]string{"a": "3"})
	got, err := New(nil).Compare(t.Context(), repo, 7, history[2])
	if want := (forge.Comparison{Base: history[0], Ahead: 2}); err != nil || got != want {
		t.Errorf("Compare = %+v, %v; want %+v", got, err, want)
	}
	// A tag can have the name of the branch.
	for _, call := range github.Calls() {
		if strings.Contains(call, "/compare/") && !strings.HasSuffix(call, "/compare/"+history[0]+"..."+history[2]) {
			t.Errorf("the call %q does not name the two commits", call)
		}
	}
}

func TestCompareNeedsEachAnswerOfGitHub(t *testing.T) {
	for _, call := range []string{"pr view", "git/ref/heads/main", "/compare/", "?per_page=1", "GET repos/owner/repo"} {
		github := fakegh.Install(t, "bot")
		remote, history := historyOf(t, github, map[string]string{"a": "1"}, map[string]string{"a": "2"})
		newer := forgetest.Git(t, remote, "commit-tree", history[0]+"^{tree}", "-p", history[0], "-m", "base")
		forgetest.Git(t, remote, "update-ref", "refs/heads/main", newer)
		if got, err := New(nil).Compare(t.Context(), repo, 7, history[1]); err != nil || got != (forge.Comparison{Base: newer, Ahead: 1, Behind: 1}) {
			t.Fatalf("Compare = %+v, %v; want 1 commit on each side", got, err)
		}
		github.FailOn(call, "gh: Server Error (HTTP 502)")
		if got, err := New(nil).Compare(t.Context(), repo, 7, history[1]); !forge.IsTransient(err) || got != (forge.Comparison{}) {
			t.Errorf("with %s failing, Compare = %+v, %v; want a transient error", call, got, err)
		}
	}
}

func TestPullDiffOverTheLimitIsAPermanentError(t *testing.T) {
	_, history := historyOf(t, fakegh.Install(t, "bot"), map[string]string{"a": "a\n"}, map[string]string{"a": "b\n"}, map[string]string{"a": strings.Repeat("x\n", 5<<20)})
	host := New(nil)
	want := "@@ -1 +1 @@\n-a\n+b\n"
	if got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[1]); err != nil || !strings.HasPrefix(got, "diff --git a/a b/a\n") || !strings.HasSuffix(got, want) {
		t.Fatalf("PullDiff = %q, %v; want it to end in %q", got, err, want)
	}
	got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[2])
	if got != "" || !forge.IsPermanent(err) || forge.IsTransient(err) || !strings.Contains(err.Error(), "exceeds 8 MiB") {
		t.Fatalf("PullDiff of an oversized diff = %d bytes, %v", len(got), err)
	}
}

func TestPullDiffOver20000LinesIsAPermanentError(t *testing.T) {
	const others = 6 // the header of the file and of the hunk, and the removed line
	_, history := historyOf(t, fakegh.Install(t, "bot"), map[string]string{"a": "a\n"},
		map[string]string{"a": strings.Repeat("x\n", 20000-others)}, map[string]string{"a": strings.Repeat("x\n", 20001-others)})
	host := New(nil)
	if got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[1]); err != nil || strings.Count(got, "\n") != 20000 {
		t.Fatalf("PullDiff = %d lines, %v; want 20000", strings.Count(got, "\n"), err)
	}
	got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[2])
	if got != "" || !forge.IsPermanent(err) || forge.IsTransient(err) || !strings.Contains(err.Error(), "exceeded the maximum number of lines (20000)") {
		t.Fatalf("PullDiff of 20001 lines = %d bytes, %v; want a permanent error that names the limit", len(got), err)
	}
}

func TestPullDiffOver300FilesIsAPermanentError(t *testing.T) {
	const header = "diff --git a/a b/a\n"
	files := map[string]string{"a": header + "new\n" + header}
	for number := range 299 {
		files[fmt.Sprintf("file-%d", number)] = header
	}
	_, history := historyOf(t, fakegh.Install(t, "bot"), map[string]string{"a": header + "old\n" + header}, files, map[string]string{"one-more": "x\n"})
	host := New(nil)
	if got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[1]); err != nil || strings.Count(got, "\nindex ") != 300 {
		t.Fatalf("PullDiff = %d files, %v; want 300", strings.Count(got, "\nindex "), err)
	}
	got, err := host.PullDiff(t.Context(), repo, 7, history[0], history[2])
	if got != "" || !forge.IsPermanent(err) || forge.IsTransient(err) || !strings.Contains(err.Error(), "the diff exceeded the maximum number of files (300)") {
		t.Fatalf("PullDiff of 301 files = %d bytes, %v; want a permanent error that names the limit", len(got), err)
	}
}
