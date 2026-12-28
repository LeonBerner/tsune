package cli

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/tui"
)

type port struct {
	tui.Server
	plane *decisionsPlane
	calls *recordingServer
	inbox func(t *testing.T, ready func(tui.Inbox) bool) tui.Inbox
	url   string
}

func (p *decisionsPlane) servesAScreen(t *testing.T, revision int32) (calls *recordingServer, url string) {
	t.Helper()
	calls = p.serveAt(t, revision)
	return calls, httptestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serveQuietStream(w, r) {
			calls.Config.Handler.ServeHTTP(w, r)
		}
	}))
}

func portAt(t *testing.T, plane *decisionsPlane, revision int32) *port {
	t.Helper()
	ownTerminal(t)
	calls, url := plane.servesAScreen(t, revision)
	server := &serverOfPerson{options: &commandOptions{}, flags: serverFlags{url: url, token: secretToken}}
	server.token.Store(secretToken)
	told, ended := make(chan tui.Inbox, 1000), make(chan struct{})
	ctx, leave := context.WithCancel(t.Context())
	go func() {
		defer close(ended)
		server.Follow(ctx, func(inbox tui.Inbox) { told <- inbox })
	}()
	t.Cleanup(func() { leave(); <-ended })
	p := &port{Server: server, plane: plane, calls: calls, url: url, inbox: func(t *testing.T, ready func(tui.Inbox) bool) tui.Inbox {
		t.Helper()
		for {
			select {
			case inbox := <-told:
				if ready(inbox) {
					return inbox
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the port does not tell what the test waits for")
			}
		}
	}}
	p.inbox(t, func(inbox tui.Inbox) bool { return inbox.List != nil })
	return p
}

var decisionsOnScreen = map[string]jobwords.Decision{"approve": jobwords.Approval, "deny": jobwords.Denial}

func requireSafe(t *testing.T, reason string) {
	t.Helper()
	requireNoControls(t, reason)
	if strings.Contains(reason, secretToken) || strings.TrimSpace(reason) == "" {
		t.Errorf("the reason %q is empty, or it is not safe on a terminal", reason)
	}
}

func (p *port) asks(t *testing.T, decision jobwords.Decision) tui.Question {
	t.Helper()
	question, none := p.Ask(t.Context(), jobID, decision)
	if question == nil {
		t.Fatalf("the port gives no question, and it says %q", none.Reason)
	}
	return question
}

func TestThePortSendsTheAnswerToTheQuestionThatItGave(t *testing.T) {
	for name, decision := range decisionsOnScreen {
		t.Run(name, func(t *testing.T) {
			p := portAt(t, decisionsOf(atAGateToDecide()), clientRevision.Revision)
			question := p.asks(t, decision)
			if !proto.Equal(question.Page(), atAGateToDecide()) || !proto.Equal(question.Change(), p.plane.shown) {
				t.Errorf("the question has the page %v and the change %v, want what the server gave", question.Page(), question.Change())
			}
			p.plane.requireNothing(t)
			if answered := question.Send(t.Context()); answered.Outcome != tui.Taken || answered.Reason != "" {
				t.Errorf("the answer is %+v, want that Tsune took it", answered)
			}
			p.plane.requireOnly(t, decisionCases()[name].request)
		})
	}
}

func TestThePortNamesTheRunOfTheQuestionAlsoIfTheJobMovedOn(t *testing.T) {
	for name, decision := range decisionsOnScreen {
		t.Run(name, func(t *testing.T) {
			p := portAt(t, decisionsOf(atAGateToDecide()), clientRevision.Revision)
			question := p.asks(t, decision)
			p.plane.becomes(atTheNextGate())
			answered := question.Send(t.Context())
			if answered.Outcome != tui.Refused || answered.Page.GetJob().GetGate().GetRunId() != nextRun {
				t.Errorf("the answer is %+v, want a refusal and the page of the new gate", answered)
			}
			requireSays(t, answered.Reason, "since you read this gate")
			p.plane.requireOnly(t, decisionCases()[name].request)
		})
	}
}

func TestThePortSaysWhyThereIsNoQuestion(t *testing.T) {
	unnamed := atAGateToDecide()
	unnamed.Job.Gate.RunId = ""
	for name, test := range map[string]struct {
		page    *tsunev1.GetJobResponse
		arrange func(*decisionsPlane)
		says    string
		noPage  bool
	}{
		"the job runs":            {page: jobIn(jobID, stateRunning, inWorking), says: "not wait at a gate"},
		"the server names no run": {page: unnamed, says: "run"},
		"no change": {page: atAGateToDecide(), arrange: func(p *decisionsPlane) {
			p.unread = connect.NewError(connect.CodeInternal, errors.New(hostile+secretToken))
		}, noPage: true, says: "change"},
		"the change is of a new run": {page: atAGateToDecide(), arrange: func(p *decisionsPlane) { p.shown.RunId = nextRun }, says: "moved on"},
	} {
		for command, decision := range decisionsOnScreen {
			t.Run(name+"/"+command, func(t *testing.T) {
				plane := decisionsOf(test.page)
				if test.arrange != nil {
					test.arrange(plane)
				}
				p := portAt(t, plane, clientRevision.Revision)
				question, none := p.Ask(t.Context(), jobID, decision)
				if question != nil {
					t.Fatal("the port gives a question that nobody can answer")
				}
				requireSafe(t, none.Reason)
				requireSays(t, none.Reason, test.says)
				if !test.noPage && !proto.Equal(none.Page, test.page) {
					t.Errorf("the page is %v, want how the job stands", none.Page)
				}
				p.plane.requireNothing(t)
			})
		}
	}
	t.Run("the server refuses an approval", func(t *testing.T) {
		page := atAGateThatTakesNoApproval()
		page.Job.Gate.ApprovalRefused += hostile + secretToken
		p := portAt(t, decisionsOf(page), clientRevision.Revision)
		_, none := p.Ask(t.Context(), jobID, jobwords.Approval)
		requireSafe(t, none.Reason)
		requireSays(t, none.Reason, `pipeline changed at step "new"`, `goes on from step "build"`)
		if none.Page.GetJob().GetGate().GetApprovalRefused() == "" {
			t.Errorf("the page is %v, want the gate that takes no approval", none.Page)
		}
		p.asks(t, jobwords.Denial)
	})
}

func TestAnApprovalNeedsAServerThatShowsTheWholeQuestion(t *testing.T) {
	for _, revision := range []int32{inboxRevision, 16} {
		p := portAt(t, decisionsOf(atAGateToDecide()), revision)
		question, none := p.Ask(t.Context(), jobID, jobwords.Approval)
		if question != nil {
			t.Errorf("a server of revision %d can hide a part of the question, and the port asks", revision)
		}
		requireSafe(t, none.Reason)
		requireSays(t, none.Reason, "update the server")
		p.asks(t, jobwords.Denial)
	}
}

func TestThePortSaysWhatBecameOfAnAnswer(t *testing.T) {
	refusal := func(code connect.Code) func(*decisionsPlane) {
		return func(p *decisionsPlane) { p.refusal = connect.NewError(code, errors.New("no "+secretToken+hostile)) }
	}
	lost := func(instead func(http.ResponseWriter, *http.Request) bool) func(*decisionsPlane) {
		return func(p *decisionsPlane) { p.afterwork = instead }
	}
	for name, test := range map[string]struct {
		arrange func(*decisionsPlane)
		want    tui.Outcome
	}{
		"failed precondition": {refusal(connect.CodeFailedPrecondition), tui.Refused}, "permission denied": {refusal(connect.CodePermissionDenied), tui.Refused},
		"not found": {refusal(connect.CodeNotFound), tui.Refused}, "unauthenticated": {refusal(connect.CodeUnauthenticated), tui.Refused}, "invalid argument": {refusal(connect.CodeInvalidArgument), tui.Refused},
		"internal": {refusal(connect.CodeInternal), tui.NotClear}, "unknown": {refusal(connect.CodeUnknown), tui.NotClear}, "unavailable": {refusal(connect.CodeUnavailable), tui.NotClear},
		"the connection ends": {lost(func(http.ResponseWriter, *http.Request) bool { return false }), tui.NotKnown},
		"a proxy answers":     {lost(func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(http.StatusBadGateway); return true }), tui.NotKnown},
	} {
		for command, decision := range decisionsOnScreen {
			t.Run(name+"/"+command, func(t *testing.T) {
				plane := decisionsOf(atAGateToDecide())
				test.arrange(plane)
				p := portAt(t, plane, clientRevision.Revision)
				question := p.asks(t, decision)
				reads := callsOf(p.calls, tsunev1connect.JobServiceGetJobProcedure)
				answered := question.Send(t.Context())
				if answered.Outcome != test.want || !proto.Equal(answered.Page, atAGateToDecide()) {
					t.Errorf("the answer is %+v, want the outcome %d and how the job stands", answered, test.want)
				}
				requireSafe(t, answered.Reason)
				if more := callsOf(p.calls, tsunev1connect.JobServiceGetJobProcedure) - reads; more != 1 {
					t.Errorf("the port reads the job %d times after the answer, want once", more)
				}
				p.plane.requireOnly(t, decisionCases()[command].request)
			})
		}
	}
}

func TestAnAnswerOfAServerThatHangsEnds(t *testing.T) {
	limit := operatorCallTimeout
	t.Cleanup(func() { operatorCallTimeout = limit })
	plane, hangs := decisionsOf(atAGateToDecide()), make(chan struct{})
	t.Cleanup(func() { close(hangs) })
	plane.afterwork = func(_ http.ResponseWriter, r *http.Request) bool {
		select {
		case <-r.Context().Done():
		case <-hangs:
		}
		return true
	}
	p := portAt(t, plane, clientRevision.Revision)
	operatorCallTimeout = 200 * time.Millisecond
	started := time.Now()
	answered := p.asks(t, jobwords.Approval).Send(t.Context())
	if answered.Outcome != tui.NotKnown || time.Since(started) > 10*time.Second {
		t.Errorf("after %s the answer is %+v, want one that nobody knows after the time limit", time.Since(started), answered)
	}
	requireSafe(t, answered.Reason)
	p.plane.requireOnly(t, decisionCases()["approve"].request)
}

func TestTheEndOfThePersonEndsTheCallsOfThePort(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	inside := make(chan struct{}, 1)
	plane.afterwork = func(_ http.ResponseWriter, r *http.Request) bool {
		inside <- struct{}{}
		<-r.Context().Done()
		return true
	}
	p := portAt(t, plane, clientRevision.Revision)
	gone, leave := context.WithCancel(t.Context())
	leave()
	if question, none := p.Ask(gone, jobID, jobwords.Approval); question != nil || none.Page != nil {
		t.Errorf("nobody waits for the question, and the port gives %v and %+v", question, none)
	}
	question := p.asks(t, jobwords.Approval)
	ctx, leaves := context.WithCancel(t.Context())
	ended := make(chan tui.Answered, 1)
	go func() { ended <- question.Send(ctx) }()
	<-inside
	leaves()
	select {
	case answered := <-ended:
		if answered.Outcome != tui.NotKnown {
			t.Errorf("the answer is %+v, want one that nobody knows", answered)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the port waits for the server after the person left")
	}
}

func TestThePageOfAJobHasItsAddressInTheWebApp(t *testing.T) {
	p := portAt(t, decisionsOf(atAGateToDecide()), clientRevision.Revision)
	p.Open(jobID)
	page := p.inbox(t, func(inbox tui.Inbox) bool { return inbox.Page.Job != "" }).Page
	if want := p.url + "/#/jobs/" + jobID; page.WebApp != want {
		t.Errorf("the address is %q, want %q", page.WebApp, want)
	}
}

func TestTheAddressInTheWebAppHidesThePassword(t *testing.T) {
	ownTerminal(t)
	_, url := decisionsOf(atAGateToDecide()).servesAScreen(t, clientRevision.Revision)
	server := &serverOfPerson{options: &commandOptions{}, flags: serverFlags{url: strings.Replace(url, "://", "://octo:private-password@", 1), token: secretToken}}
	server.token.Store(secretToken)
	server.Open(jobID)
	ctx, leave := context.WithTimeout(t.Context(), 20*time.Second)
	defer leave()
	webApp := ""
	server.Follow(ctx, func(inbox tui.Inbox) {
		if inbox.Page.Job != "" {
			webApp = inbox.Page.WebApp
			leave()
		}
	})
	if strings.Contains(webApp, "private-password") || !strings.HasSuffix(webApp, "/#/jobs/"+jobID) {
		t.Errorf("the address is %q", webApp)
	}
}
