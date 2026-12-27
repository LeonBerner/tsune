package jobwords

import (
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

// NowIn says in one text what a job does while Tsune goes on with it. It can hold escape sequences of an agent, so
// pass it through termtext.OneLine, and start no line of the screen with it.
func NowIn(page *tsunev1.GetJobResponse) string {
	job := page.GetJob()
	state := State(job.GetState())
	switch job.GetState() {
	case tsunev1.JobState_JOB_STATE_QUEUED:
		var reasons []string
		for _, reason := range page.GetWait().GetReasons() {
			reasons = append(reasons, WaitReason(reason))
		}
		return joined(": ", state, joined(". ", reasons...))
	case tsunev1.JobState_JOB_STATE_RUNNING:
		for _, step := range page.GetProgress() {
			if step.GetState() == tsunev1.StepState_STEP_STATE_RUNNING {
				return state + " step " + step.GetName()
			}
		}
		return state
	}
	if job.GetPullRequest() != nil {
		return state + ", " + pullRequestText(job.GetPullRequest())
	}
	return state
}

// OutcomeOf says in one text how a job stands, and why, after Tsune stopped its work on it. It can hold escape
// sequences of an agent, so pass it through termtext.OneLine, and start no line of the screen with it.
func OutcomeOf(page *tsunev1.GetJobResponse) string {
	job := page.GetJob()
	pull, hold := "", ""
	if job.GetPullRequest() != nil {
		pull = pullRequestText(job.GetPullRequest())
		if page.GetHold() != "" {
			hold = "on hold: " + page.GetHold()
		}
	}
	// The texts of others can be long, and a client cuts the end.
	return joined(", ", stateAndGroup(job), pull, reasonOf(page), hold)
}

func reasonOf(page *tsunev1.GetJobResponse) string {
	job := page.GetJob()
	gate, held := job.GetGate(), job.GetHeldPush()
	refused := gate.GetDecision() == tsunev1.GateDecision_GATE_DECISION_DENIED || gate.GetDecision() == tsunev1.GateDecision_GATE_DECISION_TIMED_OUT
	switch {
	case waitsAtGate(job):
		return joined(": ", "step "+gate.GetStep(), gate.GetMessage())
	case job.GetState() == tsunev1.JobState_JOB_STATE_CANCELLED && refused:
		return joined(": ", "step "+decisionText(gate), gate.GetReason())
	case job.GetState() != tsunev1.JobState_JOB_STATE_FAILED:
		return ""
	case job.GetOverBudget() != nil:
		return spentOf(job.GetOverBudget())
	case held != nil:
		return joined(": ", "the push guard held the push of step "+held.GetStep(), strings.Join(held.GetFindings(), "; "))
	}
	step, why := FailureOf(page)
	if step != "" {
		step = "step " + step
	}
	return joined(": ", step, why)
}

func joined(separator string, texts ...string) string {
	var some []string
	for _, text := range texts {
		if text != "" {
			some = append(some, text)
		}
	}
	return strings.Join(some, separator)
}
