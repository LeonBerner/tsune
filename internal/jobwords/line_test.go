package jobwords

import (
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestOneLineSaysWhyTsuneDoesNotGoOnWithAJob(t *testing.T) {
	const (
		person = tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON
		ended  = tsunev1.JobGroup_JOB_GROUP_ENDED
	)
	pull := &tsunev1.PullRequest{Number: 7, State: tsunev1.PullRequestState_PULL_REQUEST_STATE_OPEN}
	cancelledAt := func(gate *tsunev1.Gate) *tsunev1.GetJobResponse {
		return &tsunev1.GetJobResponse{Job: &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_CANCELLED, Group: ended, Gate: gate}}
	}
	for want, page := range map[string]*tsunev1.GetJobResponse{
		"unspecified": {},
		"pr_ready (needs-person), #7 (open), on hold: Look at the migration": {
			Job: &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_PR_READY, Group: person, PullRequest: pull}, Hold: "Look at the migration",
		},
		"waiting (needs-person), #7 (open), step approve: Go on?": {
			Job: &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_WAITING, Group: person, PullRequest: pull, Gate: &tsunev1.Gate{Step: "approve", Message: "Go on?"}},
		},
		"done (ended)": {
			Job: &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_DONE, Group: ended, Gate: &tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED}},
		},
		"cancelled (ended), step approve denied by ana: Not now": cancelledAt(&tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_DENIED, DecidedBy: "ana", Reason: "Not now"}),
		"cancelled (ended), step approve timed out":              cancelledAt(&tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_TIMED_OUT}),
		"cancelled (ended)": cancelledAt(&tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED}),
		"failed, a step stopped": {
			Job:  &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_FAILED, Group: tsunev1.JobGroup_JOB_GROUP_FAILED},
			Runs: []*tsunev1.Run{{Report: &tsunev1.RunReport{Summary: "a step stopped"}}},
		},
	} {
		if got := OutcomeOf(page); got != want {
			t.Errorf("the line is %q, want %q", got, want)
		}
	}
}
