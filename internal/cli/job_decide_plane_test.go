package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

const (
	nextRun      = "run_9f1c22aa00bb44cc"
	judgedCommit = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
	nextCommit   = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	pullURL      = "https://github.com/owner/repo/pull/7"
	asksHere     = "[y/N] "
)

type decisionCase struct {
	command string
	more    []string
	page    func() *tsunev1.GetJobResponse
	moved   func() *tsunev1.GetJobResponse
	flag    string
	read    string
	request proto.Message
	done    string
	needs   int32
}

func (c decisionCase) args(more ...string) []string {
	return slices.Concat([]string{c.command, jobID}, c.more, more)
}

func decisionCases() map[string]decisionCase {
	const message = "Use the other API"
	return map[string]decisionCase{
		"approve":   {"approve", nil, atAGateToDecide, atTheNextGate, "--run", lastRun, &tsunev1.ApproveGateRequest{JobId: jobID, RunId: lastRun}, "approved", 14},
		"deny":      {"deny", nil, atAGateToDecide, atTheNextGate, "--run", lastRun, &tsunev1.DenyGateRequest{JobId: jobID, RunId: lastRun}, "denied", 9},
		"send-back": {"send-back", []string{"--message", message}, atAGateToDecide, atTheNextGate, "--run", lastRun, &tsunev1.SendBackGateRequest{JobId: jobID, RunId: lastRun, Message: message}, "sent back", 9},
		"merge":     {"merge", nil, judgedJob, judgedAgain, "--commit", judgedCommit, &tsunev1.MergePullRequestRequest{JobId: jobID, HeadSha: judgedCommit}, "merged", 12},
		"held push": {"rerun", []string{"--allow-held-push"}, heldJob, heldAgain, "--run", lastRun, &tsunev1.RerunJobRequest{JobId: jobID, FromStep: "publish", AllowHeldPush: true, RunId: lastRun}, "runs again", 14},
	}
}

var atGate = []string{"approve", "deny", "send-back"}

func atAGateToDecide() *tsunev1.GetJobResponse {
	page := atAGate()
	page.Job.Gate.SendBackTo = "build"
	return page
}

func atTheNextGate() *tsunev1.GetJobResponse {
	page := atAGateToDecide()
	page.Job.Gate.Step, page.Job.Gate.Message, page.Job.Gate.RunId = "approve-prod", "Deploy to production?", nextRun
	page.Runs = append(page.Runs, runIn(nextRun, tsunev1.RunState_RUN_STATE_WAITING))
	return page
}

func judgedJob() *tsunev1.GetJobResponse {
	page := jobIn(jobID, statePRReady, inNeedsPerson)
	page.Job.PullRequest = &tsunev1.PullRequest{Number: 7, State: tsunev1.PullRequestState_PULL_REQUEST_STATE_OPEN, Url: pullURL}
	page.Job.MergeGate = &tsunev1.MergeGate{Decision: tsunev1.MergeDecision_MERGE_DECISION_HUMAN_REVIEW, Risk: tsunev1.MergeRisk_MERGE_RISK_HIGH, Reason: "Drops a column."}
	page.Hold = "Left open: a person must look at the migration."
	judged := runIn(lastRun, tsunev1.RunState_RUN_STATE_SUCCEEDED)
	judged.HeadSha = judgedCommit
	page.Runs = []*tsunev1.Run{runIn(firstRun, tsunev1.RunState_RUN_STATE_SUCCEEDED), judged}
	return page
}

func judgedAgain() *tsunev1.GetJobResponse {
	page := judgedJob()
	judged := runIn(nextRun, tsunev1.RunState_RUN_STATE_SUCCEEDED)
	judged.HeadSha = nextCommit
	page.Runs = append(page.Runs, judged)
	return page
}

func heldJob() *tsunev1.GetJobResponse {
	page := failedJob()
	page.Job.HeldPush = &tsunev1.HeldPush{Step: "publish", RunId: lastRun, Findings: []string{"changes protected path go.mod", "changes protected path .github/ci.yml"}}
	page.Runs = []*tsunev1.Run{runIn(lastRun, tsunev1.RunState_RUN_STATE_FAILED)}
	page.RerunSteps, page.RerunFrom = []string{"plan", "publish"}, "publish"
	return page
}

func heldAgain() *tsunev1.GetJobResponse {
	page := heldJob()
	page.Job.HeldPush.RunId, page.Job.HeldPush.Findings = nextRun, []string{"changes protected path go.sum"}
	page.Runs = append(page.Runs, runIn(nextRun, tsunev1.RunState_RUN_STATE_FAILED))
	return page
}

func changedFile(path string, kind tsunev1.FileChangeKind, lines ...string) *tsunev1.FileChange {
	return &tsunev1.FileChange{Path: path, Kind: kind, Hunks: []*tsunev1.DiffHunk{{OldStart: 1, NewStart: 1, Lines: lines}}}
}

const (
	addedFile    = tsunev1.FileChangeKind_FILE_CHANGE_KIND_ADDED
	modifiedFile = tsunev1.FileChangeKind_FILE_CHANGE_KIND_MODIFIED
	deletedFile  = tsunev1.FileChangeKind_FILE_CHANGE_KIND_DELETED
	renamedFile  = tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED
)

type decisionsPlane struct {
	*changesPlane
	shown    *tsunev1.GetGateChangeResponse
	unread   error
	answered proto.Message
}

func decisionsOf(page *tsunev1.GetJobResponse) *decisionsPlane {
	return &decisionsPlane{changesPlane: changesOf(page), shown: &tsunev1.GetGateChangeResponse{
		RunId:   lastRun,
		Commits: []*tsunev1.CommitChange{{Sha: judgedCommit, Subject: "Try again", Files: []*tsunev1.FileChange{changedFile("retry.go", addedFile, "+one", "+two")}}},
	}}
}

func (p *decisionsPlane) serve(t *testing.T) *recordingServer {
	return p.serveAt(t, clientRevision.Revision)
}

func (p *decisionsPlane) serveAt(t *testing.T, server int32) *recordingServer {
	t.Helper()
	side := clientRevision
	side.Revision, side.OldestAccepted = server, 1
	mux := onlyServerService(atRevision(side))
	jobs, handler := tsunev1connect.NewJobServiceHandler(p, connect.WithReadMaxBytes(maxCall))
	reads := []string{tsunev1connect.JobServiceGetJobProcedure, tsunev1connect.JobServiceListJobsProcedure, tsunev1connect.JobServiceGetGateChangeProcedure}
	mux.Handle("/api"+jobs, http.StripPrefix("/api", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.afterwork == nil || slices.Contains(reads, r.URL.Path) {
			handler.ServeHTTP(w, r)
			return
		}
		loseAnswer(handler, p.afterwork)(w, r)
	})))
	return recordCalls(t, mux)
}

func (p *decisionsPlane) becomes(page *tsunev1.GetJobResponse) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.jobs = []*tsunev1.GetJobResponse{page}
}

func (p *decisionsPlane) GetJob(_ context.Context, request *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	page, err := p.find(request.Msg.JobId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(proto.CloneOf(page)), nil
}

func (p *decisionsPlane) GetGateChange(_ context.Context, request *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.find(request.Msg.JobId); err != nil || p.unread != nil {
		return nil, cmp.Or(err, p.unread)
	}
	return connect.NewResponse(proto.CloneOf(p.shown)), nil
}

func (p *decisionsPlane) decide(id string, request proto.Message, to tsunev1.JobState, rule func(page *tsunev1.GetJobResponse) string) (*tsunev1.Job, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	page, err := p.find(id)
	if err != nil {
		return nil, err
	}
	p.changes = append(p.changes, proto.Clone(request))
	if p.refusal != nil {
		return nil, p.refusal
	}
	if reason := rule(page); reason != "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(reason))
	}
	job := proto.CloneOf(page.Job)
	job.State, job.Group = to, inWorking
	return job, nil
}

func waitsForRun(run string) func(page *tsunev1.GetJobResponse) string {
	return func(page *tsunev1.GetJobResponse) string {
		switch gate := page.Job.Gate; {
		case page.Job.State != stateWaiting || gate == nil || gate.Decision != 0:
			return "the job is not waiting at a gate"
		case run != "" && run != gate.RunId:
			return "the job ran again since you read this gate; read the gate again"
		}
		return ""
	}
}

func (p *decisionsPlane) ApproveGate(_ context.Context, request *connect.Request[tsunev1.ApproveGateRequest]) (*connect.Response[tsunev1.ApproveGateResponse], error) {
	job, err := p.decide(request.Msg.JobId, request.Msg, stateQueued, waitsForRun(request.Msg.RunId))
	answer := &tsunev1.ApproveGateResponse{Job: job}
	p.answered = answer
	return connect.NewResponse(answer), err
}

func (p *decisionsPlane) DenyGate(_ context.Context, request *connect.Request[tsunev1.DenyGateRequest]) (*connect.Response[tsunev1.DenyGateResponse], error) {
	job, err := p.decide(request.Msg.JobId, request.Msg, stateCancelled, waitsForRun(request.Msg.RunId))
	answer := &tsunev1.DenyGateResponse{Job: job}
	p.answered = answer
	return connect.NewResponse(answer), err
}

func (p *decisionsPlane) SendBackGate(_ context.Context, request *connect.Request[tsunev1.SendBackGateRequest]) (*connect.Response[tsunev1.SendBackGateResponse], error) {
	job, err := p.decide(request.Msg.JobId, request.Msg, stateQueued, waitsForRun(request.Msg.RunId))
	answer := &tsunev1.SendBackGateResponse{Job: job}
	p.answered = answer
	return connect.NewResponse(answer), err
}

func (p *decisionsPlane) MergePullRequest(_ context.Context, request *connect.Request[tsunev1.MergePullRequestRequest]) (*connect.Response[tsunev1.MergePullRequestResponse], error) {
	job, err := p.decide(request.Msg.JobId, request.Msg, stateDone, func(page *tsunev1.GetJobResponse) string {
		judged := ""
		for _, run := range page.Runs {
			judged = cmp.Or(run.HeadSha, judged)
		}
		switch {
		case page.Job.State != statePRReady:
			return "no pull request of the job waits for a merge"
		case request.Msg.HeadSha != "" && request.Msg.HeadSha != judged:
			return "the merge gate judged another commit since you read pull request #7, so read it again"
		}
		return ""
	})
	answer := &tsunev1.MergePullRequestResponse{Job: job}
	p.answered = answer
	return connect.NewResponse(answer), err
}

func (p *decisionsPlane) RerunJob(ctx context.Context, request *connect.Request[tsunev1.RerunJobRequest]) (*connect.Response[tsunev1.RerunJobResponse], error) {
	job, err := p.decide(request.Msg.JobId, request.Msg, stateQueued, func(page *tsunev1.GetJobResponse) string {
		switch held := page.Job.HeldPush; {
		case page.Job.State != stateFailed:
			return "the job is still running"
		case request.Msg.AllowHeldPush && held == nil:
			return "no push was held at that step, so there is none to allow"
		case request.Msg.AllowHeldPush && request.Msg.RunId != held.RunId:
			return "the job ran again since you read what the push guard found; read the findings again"
		}
		return ""
	})
	answer := &tsunev1.RerunJobResponse{Job: job}
	p.answered = answer
	return connect.NewResponse(answer), err
}

func (p *decisionsPlane) requireOnly(t *testing.T, want proto.Message) {
	t.Helper()
	if got := p.asked(); len(got) != 1 || !proto.Equal(got[0], want) {
		t.Errorf("the server gets %v, want one time %v", got, want)
	}
}

func (p *decisionsPlane) requireNothing(t *testing.T) {
	t.Helper()
	if got := p.asked(); len(got) != 0 {
		t.Errorf("the server gets %v, want nothing", got)
	}
}

func decideAt(t *testing.T, url string, args ...string) commandRun {
	t.Helper()
	return runWithInput(t, unreadInput{t}, jobArgs(url, args...)...)
}

type askedPerson struct {
	columns    int
	typed      string
	whenAsked  func()
	interrupts bool
}

func (p askedPerson) decides(t *testing.T, url string, args ...string) (got commandRun, screen string) {
	t.Helper()
	return p.runs(t, jobArgs(url, args...)...)
}

func (p askedPerson) runs(t *testing.T, args ...string) (got commandRun, screen string) {
	t.Helper()
	person := terminaltest.Sit(t)
	terminaltest.SetSize(t, person.Terminal, cmp.Or(p.columns, 100), 50)
	terminaltest.KeepOutput(t, person.Terminal)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var stdout bytes.Buffer
	ended := make(chan int, 1)
	go func() { ended <- Execute(ctx, args, person.Terminal, &stdout, person.Terminal, "test") }()
	before, answered := "", false
	for {
		select {
		case code := <-ended:
			return commandRun{code: code, stdout: stdout.String()}, person.AllBytes(t)
		case <-time.After(10 * time.Millisecond):
			seen := person.Seen()
			// A slow screen can stop at a "[y/N] " of somebody else, and the command drops an answer from before its question.
			if !answered && seen == before && strings.HasSuffix(seen, "? "+asksHere) {
				answered = true
				if p.whenAsked != nil {
					p.whenAsked()
				}
				if p.interrupts {
					cancel()
					continue
				}
				person.Type(t, p.typed)
			}
			before = seen
		}
	}
}

func lastError(t *testing.T, stderr string) string {
	t.Helper()
	requireNoControls(t, stderr)
	const mark = "\ntsune: "
	at := strings.LastIndex("\n"+stderr, mark)
	if at < 0 || !strings.HasSuffix(stderr, "\n") || strings.Contains(stderr, `{"error"`) {
		t.Errorf("stderr = %q, want it to end with \"tsune: <message>\"", stderr)
		return stderr
	}
	return ("\n" + stderr)[at+len(mark):]
}

func requireNotAsked(t *testing.T, got commandRun, seen string, code int) string {
	t.Helper()
	if got.code != code || got.stdout != "" || strings.Contains(got.stderr+seen, strings.TrimSpace(asksHere)) {
		t.Errorf("got %+v and the terminal shows %q, want exit code %d, no question and nothing on stdout", got, seen, code)
	}
	return lastError(t, got.stderr+seen)
}
