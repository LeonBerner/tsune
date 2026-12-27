package cli

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

const quietForAYes = 400 * time.Millisecond

func (at decidedPlane) sits(t *testing.T, url string) *programOnTerminal {
	t.Helper()
	return openProgram(t, 100, 45, "--url", url, "--token", at.member.Token)
}

func (p *programOnTerminal) asksToDecide(t *testing.T, key, question string) {
	t.Helper()
	p.wantText(t, "enter the whole question")
	p.Type(t, "\r")
	p.wantText(t, "a approve   d deny")
	p.Type(t, key)
	p.wantText(t, question)
	time.Sleep(quietForAYes)
}

func (at decidedPlane) waitsAtTheFirstGate(t *testing.T) (job, run string) {
	t.Helper()
	job = at.StartJob(t, planetest.NewJob("on-the-screen")).Id
	return job, at.pause(t, job, "approve-spec")
}

func TestAnApprovalOnTheScreenStartsTheNextRunOnARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	program := at.sits(t, at.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	program.wantText(t, "approve-spec")
	program.Type(t, "y")
	program.wantText(t, "Approved. The job goes on with the step after the gate")
	second := at.pause(t, job, "approve-prod")

	time.Sleep(quietForAYes)
	program.Type(t, "x")
	program.wantText(t, "Deploy to production?")
	program.asksToDecide(t, "d", "Deny the gate of "+job+"?")
	program.wantText(t, "approve-prod")
	program.Type(t, "y")
	program.wantText(t, "Denied")
	page := at.WaitForState(t, job, stateCancelled)
	if len(page.Runs) != 2 || page.Runs[1].GetId() != second {
		t.Errorf("the job has the runs %v, want the 2 that paused", page.Runs)
	}
	time.Sleep(quietForAYes)
	program.quit(t)
}

func TestADenialOnTheScreenEndsTheJobOnARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	program := at.sits(t, at.URL)
	program.asksToDecide(t, "d", "Deny the gate of "+job+"?")
	program.Type(t, "y")
	program.wantText(t, "Denied")
	page := at.WaitForState(t, job, stateCancelled)
	if gate := page.Job.Gate; gate.GetDecision() != tsunev1.GateDecision_GATE_DECISION_DENIED || gate.GetDecidedBy() == "" || len(page.Runs) != 1 {
		t.Errorf("the gate is %v after %d runs, want a denial of the person", gate, len(page.Runs))
	}
	program.quit(t)
}

func TestOnlyOneOfTwoPeopleAnswersAGateOnARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	first := at.sits(t, at.URL)
	second := at.sits(t, at.URL)
	first.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	second.asksToDecide(t, "d", "Deny the gate of "+job+"?")
	first.Type(t, "y")
	second.Type(t, "y")

	results := map[*programOnTerminal]string{}
	for person, taken := range map[*programOnTerminal]string{first: "Approved.", second: "Denied."} {
		person.wantSoon(t, "a result", func(shown terminaltest.Display) bool {
			for _, result := range []string{taken, "refused", "Somebody answered this job"} {
				if strings.Contains(shown.Text(), result) {
					results[person] = result
					return true
				}
			}
			return false
		})
	}
	if taken := results[first] == "Approved."; taken == (results[second] == "Denied.") {
		t.Errorf("the people see %q and %q, want one answer that Tsune took", results[first], results[second])
	}
	want := map[bool]tsunev1.GateDecision{true: tsunev1.GateDecision_GATE_DECISION_APPROVED, false: tsunev1.GateDecision_GATE_DECISION_DENIED}[results[first] == "Approved."]
	if gate := at.Job(t, job).Job.Gate; gate.GetDecision() != want {
		t.Errorf("the gate is %v, want the decision that one person saw: %v", gate, want)
	}
	first.quit(t)
	second.quit(t)
}

func TestAGateThatOpensAgainClosesTheConfirmationOnARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, first := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	program := at.sits(t, at.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	planetest.Must(t, at.Operator.Jobs.SendBackGate, &tsunev1.SendBackGateRequest{JobId: job, RunId: first, Message: "Not yet"})
	again := at.pause(t, job, "approve-spec")
	program.wantSoon(t, "that the question changed", func(shown terminaltest.Display) bool {
		return strings.Contains(shown.Text(), "This job asks something new") || strings.Contains(shown.Text(), "Somebody answered this job")
	})
	for range 3 {
		program.Type(t, "y")
		time.Sleep(quietForAYes)
	}
	page := at.Job(t, job)
	if page.Job.State != stateWaiting || page.Job.Gate.GetRunId() != again || again == first {
		t.Errorf("the job is %s at the run %s, want it at the new gate that nobody answered", page.Job.State, page.Job.Gate.GetRunId())
	}
	program.quit(t)
}

type proxied struct {
	URL     string
	refuses atomic.Pointer[http.HandlerFunc]
	line    atomic.Pointer[line]
}

type line struct {
	context.Context
	cuts context.CancelFunc
}

func (p *proxied) connects() {
	ctx, cuts := context.WithCancel(context.Background())
	p.line.Store(&line{ctx, cuts})
}

func (at decidedPlane) behindAProxy(t *testing.T) *proxied {
	t.Helper()
	to, err := url.Parse(at.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy, forward := &proxied{}, httputil.NewSingleHostReverseProxy(to)
	proxy.connects()
	forward.FlushInterval = -1
	forward.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) }
	proxy.URL = httptestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := proxy.line.Load()
		if line.Err() != nil {
			panic(http.ErrAbortHandler)
		}
		ctx, stop := context.WithCancel(r.Context())
		defer stop()
		defer context.AfterFunc(line, stop)()
		r = r.WithContext(ctx)
		if instead := proxy.refuses.Load(); instead != nil && r.URL.Path == "/api"+tsunev1connect.JobServiceApproveGateProcedure {
			(*instead)(w, r)
			return
		}
		forward.ServeHTTP(w, r)
	}))
	return proxy
}

func TestAServerThatStopsDuringAnAnswerLeavesItOpen(t *testing.T) {
	for name, test := range map[string]struct {
		arrives bool
		state   tsunev1.JobState
	}{"after the decision": {true, stateQueued}, "before the decision": {false, stateWaiting}} {
		t.Run(name, func(t *testing.T) {
			at := twoGates(t)
			job, run := at.waitsAtTheFirstGate(t)
			ownTerminal(t)
			proxy := at.behindAProxy(t)
			var sent atomic.Int32
			stops := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				sent.Add(1)
				if test.arrives {
					planetest.Must(t, at.member.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job, RunId: run})
				}
				panic(http.ErrAbortHandler)
			})
			proxy.refuses.Store(&stops)
			program := at.sits(t, proxy.URL)
			program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
			program.Type(t, "y")
			program.wantText(t, "may have")
			program.wantText(t, "The state of the job is now "+map[bool]string{true: "queued", false: "waiting"}[test.arrives])
			time.Sleep(time.Second)
			program.Type(t, "y")
			time.Sleep(quietForAYes)
			if page := at.Job(t, job); page.Job.State != test.state || sent.Load() != 1 {
				t.Errorf("the job is %s after %d answers, want %s after one", page.Job.State, sent.Load(), test.state)
			}
			program.quit(t)
		})
	}
}

func TestAServerThatIsGoneDuringAnAnswerIsNotAskedAgain(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	proxy := at.behindAProxy(t)
	var sent atomic.Int32
	goes := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		sent.Add(1)
		proxy.line.Load().cuts()
		panic(http.ErrAbortHandler)
	})
	proxy.refuses.Store(&goes)
	program := at.sits(t, proxy.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	program.Type(t, "y")
	program.wantText(t, "may have")
	time.Sleep(quietForAYes)
	program.Type(t, "y")
	time.Sleep(quietForAYes)
	if sent.Load() != 1 {
		t.Errorf("the server gets %d answers, want one", sent.Load())
	}
	program.quit(t)
}

func TestAConfirmationWaitsForTheConnectionToARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	proxy := at.behindAProxy(t)
	program := at.sits(t, proxy.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	proxy.line.Load().cuts()
	program.wantText(t, "no connection")
	time.Sleep(quietForAYes)
	program.Type(t, "y")
	time.Sleep(quietForAYes)
	shown := program.display().Text()
	if !strings.Contains(shown, "Approve the gate of "+job+"?") || strings.Contains(shown, "y approve") {
		t.Errorf("want the confirmation with no y, and the screen is\n%s", shown)
	}
	if page := at.Job(t, job); page.Job.State != stateWaiting {
		t.Errorf("the job is %s, want it still at its gate", page.Job.State)
	}
	proxy.connects()
	program.wantText(t, "y approve")
	if page := at.Job(t, job); page.Job.State != stateWaiting {
		t.Errorf("the connection is back, and the job is %s with no new yes", page.Job.State)
	}
	time.Sleep(quietForAYes)
	program.Type(t, "y")
	program.wantText(t, "Approved.")
	at.pause(t, job, "approve-prod")
	program.quit(t)
}

func TestATextThatStartsWithAYesSendsNothingToARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	program := at.sits(t, at.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	program.Type(t, "yes please\r")
	program.wantText(t, "only y")
	time.Sleep(quietForAYes)
	if page := at.Job(t, job); page.Job.State != stateWaiting {
		t.Errorf("the job is %s, want it still at its gate", page.Job.State)
	}
	program.Type(t, "y")
	program.wantText(t, "Approved.")
	program.quit(t)
}

func TestAnApprovalThatTheServerRefusesSaysWhyOnARealControlPlane(t *testing.T) {
	at := twoGates(t)
	job, _ := at.waitsAtTheFirstGate(t)
	ownTerminal(t)
	other := at.Beside(t, planetest.Options{Factory: planetest.Pipelines(factory.Pipeline{Name: "default", Steps: []runnerv1.Step{
		{Name: "spec", Run: "true"}, {Name: "check", Run: "true"}, {Name: "approve-spec", Gate: &runnerv1.Gate{Message: "Build this spec?"}}, {Name: "deploy", Run: "true"},
	}}), Config: func(settings *config.Config) { settings.GitHub.Repositories = []string{planetest.Repository} }})
	proxy := at.behindAProxy(t)
	program := at.sits(t, proxy.URL)
	program.asksToDecide(t, "a", "Approve the gate of "+job+"?")
	to, err := url.Parse(other.URL)
	if err != nil {
		t.Fatal(err)
	}
	refuses := http.HandlerFunc(httputil.NewSingleHostReverseProxy(to).ServeHTTP)
	proxy.refuses.Store(&refuses)
	why := other.Job(t, job).Job.Gate.GetApprovalRefused()
	if why == "" {
		t.Fatal("the changed pipeline takes the approval, so this test proves nothing")
	}
	program.Type(t, "y")
	program.wantText(t, "refused")
	first, _, _ := strings.Cut(strings.ToLower(why[:1])+why[1:], ".")
	program.wantSoon(t, first, func(shown terminaltest.Display) bool {
		return strings.Contains(strings.ToLower(unwrapped(shown.Text())), strings.ToLower(unwrapped(first)))
	})
	program.wantText(t, "waiting")
	if page := at.Job(t, job); page.Job.State != stateWaiting {
		t.Errorf("the job is %s, want it still at its gate", page.Job.State)
	}
	program.quit(t)
}

func TestTheEndOfTheProgramDuringAnAnswerNamesTheJob(t *testing.T) {
	for name, keys := range map[string]string{"q": "q", "Ctrl+C": "\x03", "a signal": ""} {
		for key, words := range map[string][]string{"a": {"approval", tsunev1connect.JobServiceApproveGateProcedure}, "d": {"denial", tsunev1connect.JobServiceDenyGateProcedure}} {
			t.Run(name+" "+key, func(t *testing.T) {
				ownTerminal(t)
				plane, inside := decisionsOf(atAGateToDecide()), make(chan struct{}, 1)
				plane.afterwork = func(_ http.ResponseWriter, r *http.Request) bool {
					inside <- struct{}{}
					<-r.Context().Done()
					return true
				}
				calls, url := plane.servesAScreen(t, clientRevision.Revision)
				program := openProgram(t, 100, 45, "--url", url, "--token", secretToken)
				program.asksToDecide(t, key, "the gate of "+jobID+"?")
				program.Type(t, "y")
				<-inside
				if keys == "" {
					program.stop()
				} else {
					program.Type(t, keys)
				}
				code, left := program.wantEnd(t)
				said := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(left.Text()), beforeTheProgram))
				if code != 1 {
					t.Errorf("the exit code is %d, want 1; the terminal shows:\n%s", code, left.Text())
				}
				requireSays(t, strings.ReplaceAll(said, "\n", ""), "tsune: ", jobID, "not confirmed", "tsune job show "+jobID, words[0])
				if strings.Count(said, "tsune: ") != 1 {
					t.Errorf("the program says %q, want one message", said)
				}
				if sent := callsOf(calls, words[1]); sent != 1 {
					t.Errorf("the server gets the answer %d times, want once", sent)
				}
			})
		}
	}
}

func TestTheEndOfTheProgramAtAConfirmationSaysNothing(t *testing.T) {
	for name, keys := range map[string]string{"q": "q", "Ctrl+C": "\x03", "q directly after a yes": "yq", "Ctrl+C directly after a yes": "y\x03"} {
		t.Run(name, func(t *testing.T) {
			ownTerminal(t)
			plane := decisionsOf(atAGateToDecide())
			_, url := plane.servesAScreen(t, clientRevision.Revision)
			program := openProgram(t, 100, 45, "--url", url, "--token", secretToken)
			program.asksToDecide(t, "a", "Approve the gate of "+jobID+"?")
			program.endWith(t, keys)
			plane.requireNothing(t)
		})
	}
}

type panicsAfterAnAnswer struct{ http.RoundTripper }

func (p panicsAfterAnAnswer) RoundTrip(request *http.Request) (*http.Response, error) {
	if strings.HasSuffix(request.URL.Path, "/ApproveGate") {
		panic(panicText + " " + secretToken)
	}
	return p.RoundTripper.RoundTrip(request)
}

func TestAPanicDuringAnAnswerNamesTheJobToo(t *testing.T) {
	ownTerminal(t)
	useTransport(t, panicsAfterAnAnswer{commandTransport()})
	_, url := decisionsOf(atAGateToDecide()).servesAScreen(t, clientRevision.Revision)
	program := openProgram(t, 200, 60, "--url", url, "--token", secretToken)
	program.asksToDecide(t, "a", "Approve the gate of "+jobID+"?")
	program.Type(t, "y")
	code, _ := program.wantEnd(t)
	if code != 1 {
		t.Errorf("the exit code is %d, want 1", code)
	}
	requireSays(t, unwrapped(program.AllBytes(t)), unwrapped(panicText), jobID, "notconfirmed", "tsunejobshow"+jobID)
}
