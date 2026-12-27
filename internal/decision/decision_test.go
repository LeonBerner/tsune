package decision

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const (
	theJob     = "j_5be2d863b6ca1daf"
	theRun     = "run_4a7d1ed414474e40"
	earlierRun = "run_0cc175b9c0f1b6a8"
	theCommit  = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
	oldCommit  = "1a2b3c40000000000000000000000000000000ff"
)

var kinds = []Kind{Approve, Deny, SendBack, Merge, AllowPush}

type server struct {
	page    *tsunev1.GetJobResponse
	change  *tsunev1.GetGateChangeResponse
	fails   map[string]error
	calls   []string
	sent    []proto.Message
	answers map[string]proto.Message
}

func called[Request, Response any](s *server, name string, request *connect.Request[Request], answer *Response) (*connect.Response[Response], error) {
	s.calls = append(s.calls, name)
	if !strings.HasPrefix(name, "Get") {
		s.sent = append(s.sent, any(request.Msg).(proto.Message))
	}
	if err := s.fails[name]; err != nil {
		return nil, err
	}
	if s.answers == nil {
		s.answers = map[string]proto.Message{}
	}
	s.answers[name] = any(answer).(proto.Message)
	return connect.NewResponse(answer), nil
}

func (s *server) GetJob(_ context.Context, request *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error) {
	if request.Msg.JobId != theJob {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such job"))
	}
	return called(s, "GetJob", request, proto.CloneOf(s.page))
}

func (s *server) GetGateChange(_ context.Context, request *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error) {
	if request.Msg.JobId != theJob {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such job"))
	}
	return called(s, "GetGateChange", request, proto.CloneOf(s.change))
}

func (s *server) ApproveGate(_ context.Context, request *connect.Request[tsunev1.ApproveGateRequest]) (*connect.Response[tsunev1.ApproveGateResponse], error) {
	return called(s, "ApproveGate", request, &tsunev1.ApproveGateResponse{Job: s.page.Job})
}

func (s *server) DenyGate(_ context.Context, request *connect.Request[tsunev1.DenyGateRequest]) (*connect.Response[tsunev1.DenyGateResponse], error) {
	return called(s, "DenyGate", request, &tsunev1.DenyGateResponse{Job: s.page.Job})
}

func (s *server) SendBackGate(_ context.Context, request *connect.Request[tsunev1.SendBackGateRequest]) (*connect.Response[tsunev1.SendBackGateResponse], error) {
	return called(s, "SendBackGate", request, &tsunev1.SendBackGateResponse{Job: s.page.Job})
}

func (s *server) MergePullRequest(_ context.Context, request *connect.Request[tsunev1.MergePullRequestRequest]) (*connect.Response[tsunev1.MergePullRequestResponse], error) {
	return called(s, "MergePullRequest", request, &tsunev1.MergePullRequestResponse{Job: s.page.Job})
}

func (s *server) RerunJob(_ context.Context, request *connect.Request[tsunev1.RerunJobRequest]) (*connect.Response[tsunev1.RerunJobResponse], error) {
	return called(s, "RerunJob", request, &tsunev1.RerunJobResponse{Job: s.page.Job})
}

func (s *server) requireNothingSent(t *testing.T) {
	t.Helper()
	if len(s.sent) != 0 {
		t.Errorf("the server gets %v, want nothing", s.sent)
	}
}

func jobAt(state tsunev1.JobState, group tsunev1.JobGroup) *tsunev1.GetJobResponse {
	return &tsunev1.GetJobResponse{
		Job:  &tsunev1.Job{Id: theJob, Title: "Add a retry", State: state, Group: group},
		Runs: []*tsunev1.Run{{Id: earlierRun}, {Id: theRun}},
	}
}

func waits(sendBackTo string) *tsunev1.GetJobResponse {
	page := jobAt(tsunev1.JobState_JOB_STATE_WAITING, tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON)
	page.Job.Gate = &tsunev1.Gate{Step: "approve-spec", RunId: theRun, SendBackTo: sendBackTo}
	return page
}

func judged() *tsunev1.GetJobResponse {
	page := jobAt(tsunev1.JobState_JOB_STATE_PR_READY, tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON)
	page.Job.PullRequest = &tsunev1.PullRequest{Number: 7}
	page.Job.MergeGate = &tsunev1.MergeGate{Decision: tsunev1.MergeDecision_MERGE_DECISION_HUMAN_REVIEW, Risk: tsunev1.MergeRisk_MERGE_RISK_HIGH}
	page.Runs = []*tsunev1.Run{{Id: "run_1", HeadSha: oldCommit}, {Id: "run_2"}, {Id: "run_3", HeadSha: theCommit}, {Id: "run_4"}}
	return page
}

func held() *tsunev1.GetJobResponse {
	page := jobAt(tsunev1.JobState_JOB_STATE_FAILED, tsunev1.JobGroup_JOB_GROUP_FAILED)
	page.Job.HeldPush = &tsunev1.HeldPush{Step: "publish", RunId: theRun, Findings: []string{"changes protected path go.mod"}}
	page.RerunSteps = []string{"build", "publish"}
	return page
}

func asks(kind Kind) *server {
	s := &server{change: &tsunev1.GetGateChangeResponse{RunId: theRun, Uncommitted: []*tsunev1.FileChange{{Path: "notes.md"}}}, fails: map[string]error{}}
	switch kind {
	case Merge:
		s.page = judged()
	case AllowPush:
		s.page = held()
	default:
		s.page = waits("build")
	}
	return s
}

func mustAsk(t *testing.T, s *server, kind Kind) *Question {
	t.Helper()
	question, err := Ask(t.Context(), s, theJob, kind)
	if err != nil || question == nil {
		t.Fatalf("the question of kind %d is %v with the error %v, want a question", kind, question, err)
	}
	return question
}

func TestADecisionNamesWhatThePersonReadAlsoWhenTheJobMovedOn(t *testing.T) {
	tokens := int64(5)
	budget := &tsunev1.Budget{Tokens: &tokens}
	for kind, want := range map[Kind]struct {
		call    string
		request proto.Message
	}{
		Approve:   {"ApproveGate", &tsunev1.ApproveGateRequest{JobId: theJob, RunId: theRun, Reason: "a text"}},
		Deny:      {"DenyGate", &tsunev1.DenyGateRequest{JobId: theJob, RunId: theRun, Reason: "a text"}},
		SendBack:  {"SendBackGate", &tsunev1.SendBackGateRequest{JobId: theJob, RunId: theRun, Message: "a text"}},
		Merge:     {"MergePullRequest", &tsunev1.MergePullRequestRequest{JobId: theJob, HeadSha: theCommit}},
		AllowPush: {"RerunJob", &tsunev1.RerunJobRequest{JobId: theJob, FromStep: "publish", AllowHeldPush: true, RunId: theRun, Budget: budget}},
	} {
		s := asks(kind)
		question := mustAsk(t, s, kind)
		s.requireNothingSent(t)
		s.page = jobAt(tsunev1.JobState_JOB_STATE_WAITING, tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON)
		s.page.Job.Gate = &tsunev1.Gate{Step: "ship", RunId: "run_new", SendBackTo: "build"}
		s.page.Job.HeldPush = &tsunev1.HeldPush{Step: "ship", RunId: "run_new"}
		s.change, s.calls = &tsunev1.GetGateChangeResponse{RunId: "run_new"}, nil
		answer := Answer{Text: "a text"}
		if kind == AllowPush {
			answer.Budget = budget
		}

		got, err := question.Send(t.Context(), s, answer)

		if err != nil || len(s.sent) != 1 || !proto.Equal(s.sent[0], want.request) {
			t.Errorf("kind %d sends %v with the error %v, want one time %v", kind, s.sent, err, want.request)
		}
		if !slices.Equal(s.calls, []string{want.call}) {
			t.Errorf("kind %d calls %v after the question, want only %s", kind, s.calls, want.call)
		}
		if got != s.answers[want.call] {
			t.Errorf("kind %d gives %v, want the answer of the server", kind, got)
		}
	}
}

func TestAQuestionHasAllThatThePersonDecidesAbout(t *testing.T) {
	for _, kind := range kinds {
		s := asks(kind)
		question := mustAsk(t, s, kind)
		want, calls := theRun, []string{"GetJob", "GetGateChange"}
		if kind == Merge {
			want = theCommit
		}
		if kind == Merge || kind == AllowPush {
			calls = calls[:1]
			if question.Change != nil {
				t.Errorf("kind %d has the change %v, which is not that of the decision", kind, question.Change)
			}
		} else if !proto.Equal(question.Change, s.change) {
			t.Errorf("kind %d has the change %v, want %v", kind, question.Change, s.change)
		}
		if question.Kind != kind || question.Read != want || !proto.Equal(question.Page, s.page) {
			t.Errorf("kind %d gives %+v, want the page of the job and %s", kind, question, want)
		}
		if !slices.Equal(s.calls, calls) {
			t.Errorf("kind %d calls %v, want %v", kind, s.calls, calls)
		}
	}
}

func TestOnlyAJobThatWaitsForTheDecisionGetsTheQuestion(t *testing.T) {
	const needsPerson, working = tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON, tsunev1.JobGroup_JOB_GROUP_WORKING
	decided, eval, checks := waits("build"), judged(), judged()
	decided.Job.Gate.Decision = tsunev1.GateDecision_GATE_DECISION_APPROVED
	eval.Job.Source = "eval"
	checks.Job.Group, checks.Job.PullRequest.WaitsForChecks = working, true
	runsAgain := held()
	runsAgain.Job.State, runsAgain.Job.Group, runsAgain.Job.HeldPush = tsunev1.JobState_JOB_STATE_QUEUED, working, nil
	for name, test := range map[string]struct {
		page *tsunev1.GetJobResponse
		asks []Kind
	}{
		"a gate with a step to send back to":     {waits("build"), []Kind{Approve, Deny, SendBack}},
		"a gate with no step to send back to":    {waits(""), []Kind{Approve, Deny}},
		"a gate that somebody decided":           {decided, nil},
		"a judged pull request":                  {judged(), []Kind{Merge}},
		"a pull request that waits for checks":   {checks, nil},
		"a pull request of an eval":              {eval, nil},
		"a held push":                            {held(), []Kind{AllowPush}},
		"a job that runs again after a push":     {runsAgain, nil},
		"a job that failed":                      {jobAt(tsunev1.JobState_JOB_STATE_FAILED, tsunev1.JobGroup_JOB_GROUP_FAILED), nil},
		"a job that runs":                        {jobAt(tsunev1.JobState_JOB_STATE_RUNNING, working), nil},
		"a job that is done":                     {jobAt(tsunev1.JobState_JOB_STATE_DONE, tsunev1.JobGroup_JOB_GROUP_ENDED), nil},
		"a job in a state that nobody knows yet": {jobAt(99, needsPerson), nil},
		"an answer with no job":                  {&tsunev1.GetJobResponse{}, nil},
	} {
		for _, kind := range append([]Kind{0, 99}, kinds...) {
			s := &server{page: test.page, change: &tsunev1.GetGateChangeResponse{RunId: theRun}}
			question, err := Ask(t.Context(), s, theJob, kind)
			if slices.Contains(test.asks, kind) {
				if err != nil || question == nil {
					t.Errorf("%s: kind %d gives the error %v, want a question", name, kind, err)
				}
				continue
			}
			refused, is := errors.AsType[*NotAskedError](err)
			if !is || question != nil || !proto.Equal(refused.Page, test.page) || !slices.Equal(s.calls, []string{"GetJob"}) {
				t.Errorf("%s: kind %d gives %v, the error %#v and the calls %v; want a NotAskedError with the page, and no more calls", name, kind, question, err, s.calls)
			}
		}
	}
}

func TestADecisionThatNamesNothingIsNotAsked(t *testing.T) {
	for name, test := range map[string]struct {
		kind  Kind
		spoil func(page *tsunev1.GetJobResponse)
	}{
		"approve, a gate with no run":            {Approve, func(page *tsunev1.GetJobResponse) { page.Job.Gate.RunId = "" }},
		"deny, a gate with no run":               {Deny, func(page *tsunev1.GetJobResponse) { page.Job.Gate.RunId = "" }},
		"send back, a gate with no run":          {SendBack, func(page *tsunev1.GetJobResponse) { page.Job.Gate.RunId = "" }},
		"a push held before the update":          {AllowPush, func(page *tsunev1.GetJobResponse) { page.Job.HeldPush.RunId = "" }},
		"a merge that no gate judged":            {Merge, func(page *tsunev1.GetJobResponse) { page.Job.MergeGate = nil }},
		"a merge with no commit":                 {Merge, func(page *tsunev1.GetJobResponse) { page.Runs = []*tsunev1.Run{{Id: theRun}} }},
		"a merge whose old runs are not there":   {Merge, func(page *tsunev1.GetJobResponse) { page.Runs = nil }},
		"a merge with no gate and an old commit": {Merge, func(page *tsunev1.GetJobResponse) { page.Job.MergeGate, page.Runs = nil, page.Runs[:1] }},
	} {
		s := asks(test.kind)
		test.spoil(s.page)
		question, err := Ask(t.Context(), s, theJob, test.kind)
		if unnamed, is := errors.AsType[*UnnamedError](err); !is || question != nil || !proto.Equal(unnamed.Page, s.page) {
			t.Errorf("%s: got %v and the error %#v, want an UnnamedError with the page", name, question, err)
		}
	}
}

func TestAQuestionWithAPartThatNobodyCanReadIsNotAsked(t *testing.T) {
	silent := errors.New("the forge does not answer")
	for _, kind := range []Kind{Approve, Deny, SendBack} {
		for name, test := range map[string]struct {
			spoil func(s *server)
			err   error
		}{
			"the change does not come":        {func(s *server) { s.fails["GetGateChange"] = silent }, silent},
			"the workspace has no repository": {func(s *server) { s.change.NoRepository, s.change.Uncommitted = true, nil }, nil},
		} {
			s := asks(kind)
			test.spoil(s)
			question, err := Ask(t.Context(), s, theJob, kind)
			if hidden, is := errors.AsType[*NotShownError](err); !is || question != nil || hidden.What == "" || test.err != nil && !errors.Is(err, test.err) {
				t.Errorf("kind %d, %s: got %v and the error %#v, want a NotShownError that says what is absent and wraps %v", kind, name, question, err, test.err)
			}
		}
	}
	s := asks(AllowPush)
	s.page.Job.HeldPush.Findings = nil
	if question, err := Ask(t.Context(), s, theJob, AllowPush); question != nil {
		t.Errorf("a held push with no findings gives a question and the error %v", err)
	} else if _, is := errors.AsType[*NotShownError](err); !is {
		t.Errorf("a held push with no findings gives the error %#v, want a NotShownError", err)
	}
}

func TestTheChangeOfAnotherRunIsNotTheOneOfTheQuestion(t *testing.T) {
	for _, kind := range []Kind{Approve, Deny, SendBack} {
		for _, run := range []string{"run_new", ""} {
			s := asks(kind)
			s.change.RunId = run
			question, err := Ask(t.Context(), s, theJob, kind)
			if moved, is := errors.AsType[*MovedOnError](err); !is || question != nil || moved.Read != theRun || moved.Now != run {
				t.Errorf("kind %d with the change of %q gives %v and the error %#v, want a MovedOnError", kind, run, question, err)
			}
		}
	}
}

func TestTheErrorOfAReadStaysAsItIs(t *testing.T) {
	refusal := connect.NewError(connect.CodePermissionDenied, errors.New("you cannot read it"))
	for _, kind := range kinds {
		s := asks(kind)
		s.fails["GetJob"] = refusal
		if question, err := Ask(t.Context(), s, theJob, kind); question != nil || !errors.Is(err, refusal) {
			t.Errorf("kind %d gives %v and %v, want the error of the server", kind, question, err)
		}
	}
}

func TestOnlyWhatTheQuestionShowsHasItsName(t *testing.T) {
	run, commit := mustAsk(t, asks(Approve), Approve), mustAsk(t, asks(Merge), Merge)
	push := mustAsk(t, asks(AllowPush), AllowPush)
	for name, test := range map[string]struct {
		question *Question
		read     string
		is       bool
	}{
		"the run":                       {run, theRun, true},
		"the run of a held push":        {push, theRun, true},
		"an earlier run":                {run, earlierRun, false},
		"an earlier run of a held push": {push, earlierRun, false},
		"the start of the run":          {run, theRun[:12], false},
		"no run":                        {run, "", false},
		"a run and more":                {run, theRun + "0", false},
		"the commit":                    {commit, theCommit, true},
		"the start of the commit":       {commit, theCommit[:7], true},
		"more of the commit":            {commit, theCommit[:12], true},
		"too little of the commit":      {commit, theCommit[:6], false},
		"no commit":                     {commit, "", false},
		"the commit before":             {commit, oldCommit, false},
		"the start of the one before":   {commit, oldCommit[:9], false},
		"the middle of the commit":      {commit, theCommit[1:12], false},
		"the commit and more":           {commit, theCommit + "0", false},
	} {
		err := test.question.Names(test.read)
		if test.is && err != nil {
			t.Errorf("%s: %v, want no error", name, err)
		}
		if moved, is := errors.AsType[*MovedOnError](err); !test.is && (!is || moved.Read != test.read || moved.Now != test.question.Read) {
			t.Errorf("%s: the error is %#v, want a MovedOnError with both", name, err)
		}
	}
}

func TestAStartOfACommitIsSentAsTheWholeCommit(t *testing.T) {
	s := asks(Merge)
	question := mustAsk(t, s, Merge)
	if err := question.Names(theCommit[:7]); err != nil {
		t.Fatal(err)
	}
	if _, err := question.Send(t.Context(), s, Answer{}); err != nil {
		t.Fatal(err)
	}
	if got := s.sent[0].(*tsunev1.MergePullRequestRequest).HeadSha; got != theCommit {
		t.Errorf("the server gets the commit %q, want %q", got, theCommit)
	}
}

func TestADecisionThatFailsIsSentOneTime(t *testing.T) {
	calls := map[Kind]string{Approve: "ApproveGate", Deny: "DenyGate", SendBack: "SendBackGate", Merge: "MergePullRequest", AllowPush: "RerunJob"}
	for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeFailedPrecondition, connect.CodeDeadlineExceeded} {
		for kind, call := range calls {
			s := asks(kind)
			question := mustAsk(t, s, kind)
			refusal := connect.NewError(code, errors.New("a reason"))
			s.fails[call], s.calls = refusal, nil
			got, err := question.Send(t.Context(), s, Answer{Text: "a text"})
			if got != nil || !errors.Is(err, refusal) || !slices.Equal(s.calls, []string{call}) {
				t.Errorf("kind %d after %s gives %v, the error %v and the calls %v; want the error of the server after one call", kind, code, got, err, s.calls)
			}
		}
	}
}

func TestEachDecisionNeedsAServerThatShowsAndChecksIt(t *testing.T) {
	for kind, want := range map[Kind]int32{Approve: 14, Deny: 9, SendBack: 9, Merge: 12, AllowPush: 14} {
		if got := kind.Revision(); got != want {
			t.Errorf("kind %d needs revision %d, want %d", kind, got, want)
		}
	}
}
