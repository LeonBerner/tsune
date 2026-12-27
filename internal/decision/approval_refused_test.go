package decision

import (
	"errors"
	"slices"
	"testing"
)

func TestAnApprovalThatTheServerRefusesIsNotAsked(t *testing.T) {
	const reason = `The pipeline changed at step "new" since this job saved its change, and no approval of gate "new" covers that.`
	s := asks(Approve)
	s.page.Job.Gate.ApprovalRefused = reason

	question, err := Ask(t.Context(), s, theJob, Approve)

	refused, ok := errors.AsType[*NotAskedError](err)
	if !ok || question != nil || refused.Reason != reason || refused.Page.GetJob().GetId() != theJob {
		t.Errorf("the question is %v with the error %#v, want none, with the reason of the server", question, err)
	}
	if !slices.Equal(s.calls, []string{"GetJob"}) {
		t.Errorf("the server gets the calls %q, want only the one for the job", s.calls)
	}
	s.requireNothingSent(t)
}

func TestARefusedApprovalLeavesTheOtherDecisionsOfTheGate(t *testing.T) {
	for _, kind := range []Kind{Deny, SendBack} {
		s := asks(kind)
		s.page.Job.Gate.ApprovalRefused = "Nobody approved gate \"g1\" for this change."
		if question := mustAsk(t, s, kind); question.Read != theRun {
			t.Errorf("the question of kind %d is about run %q, want %q", kind, question.Read, theRun)
		}
	}
}

func TestADecisionThatTheJobDoesNotAskForHasNoReason(t *testing.T) {
	s := asks(Approve)
	s.page.Job.Gate = nil
	s.page.Job.State = 0
	_, err := Ask(t.Context(), s, theJob, Approve)
	if refused, ok := errors.AsType[*NotAskedError](err); !ok || refused.Reason != "" {
		t.Errorf("the error is %#v, want one with no reason", err)
	}
}

func TestAHeldPushWhoseStepCannotRunAgainIsNotAsked(t *testing.T) {
	for name, test := range map[string]struct {
		steps []string
		asked bool
	}{
		"its step runs again":       {[]string{"build", "publish"}, true},
		"only an earlier step does": {[]string{"build"}, false},
		"no step does":              {nil, false},
	} {
		s := asks(AllowPush)
		s.page.Job.HeldPush.Step, s.page.RerunSteps = "publish", test.steps
		question, err := Ask(t.Context(), s, theJob, AllowPush)
		refused, isRefused := errors.AsType[*NotAskedError](err)
		if asked := question != nil; asked != test.asked || isRefused == test.asked || isRefused && refused.Reason == "" {
			t.Errorf("%s: the question is %v with the error %#v, want it asked: %t, and a reason if not", name, question, err, test.asked)
		}
	}
}
