package jobwords

import (
	"fmt"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

// Decision is what a person decides about a job that waits for them.
type Decision int

const (
	Approval Decision = iota + 1
	Denial
	SendingBack
	Merging
	AllowingPush
)

// Noun is the decision inside a sentence, such as "Tsune sends your approval".
func (d Decision) Noun() string {
	switch d {
	case Approval:
		return "approval"
	case Denial:
		return "denial"
	}
	return "decision"
}

// Verb is what the person does, such as in "press y to approve".
func (d Decision) Verb() string {
	switch d {
	case Approval:
		return "approve"
	case Denial:
		return "deny"
	}
	return "decide"
}

// Asks has no text of others, so nobody else can write a part of the question. Only Merging uses the pull request.
func (d Decision) Asks(jobID string, pullRequest int32) string {
	switch d {
	case Approval:
		return "Approve the gate of " + jobID + "?"
	case Denial:
		return "Deny the gate of " + jobID + "?"
	case SendingBack:
		return "Send " + jobID + " back?"
	case Merging:
		return fmt.Sprintf("Merge #%d of %s?", pullRequest, jobID)
	}
	return "Allow the push of " + jobID + "?"
}

// IfYes names the step where the job runs again, so clean the name first or clean the sentence.
func (d Decision) IfYes(step string, pullRequest int32) string {
	switch d {
	case Approval:
		return "The job goes on with the step after the gate"
	case Denial:
		return "The job ends as cancelled, and does no later step"
	case SendingBack:
		return "The job runs again from step " + step + ", which reads your message"
	case Merging:
		return fmt.Sprintf("If the forge allows it, Tsune merges it, and says so on #%d", pullRequest)
	}
	return "The job runs again from step " + step + ", and pushes the change"
}

// Result goes on after the name of the job, and fact is its short form.
func (d Decision) Result(step string, pullRequest int32, isMerged bool) (text, fact string) {
	switch d {
	case Approval:
		return "is approved, and goes on after the gate", "is approved"
	case Denial:
		return "is denied, so it ended as cancelled", "is denied"
	case SendingBack:
		return "is sent back to step " + step + ", which reads your message", "is sent back"
	case Merging:
		if isMerged {
			return fmt.Sprintf("is done, because the forge merged pull request #%d", pullRequest), "is merged"
		}
		return fmt.Sprintf("went to the forge. Pull request #%d is merged, or it waits in the merge queue", pullRequest),
			"went to the forge, and its pull request is merged or waits in the merge queue"
	}
	return "runs again from step " + step + ", and may push the change that the push guard held", "runs again, and may push its change"
}

// NotAsked says why the job does not wait for this decision.
func (d Decision) NotAsked(job *tsunev1.Job) string {
	switch {
	case d == Merging && job.GetState() == tsunev1.JobState_JOB_STATE_FAILED && job.GetPullRequest() != nil:
		return "the job failed, so Tsune does not merge its pull request"
	case d == Merging:
		return "it has no pull request that waits for a person to merge it"
	case d == AllowingPush:
		return "it has no push that the push guard held"
	case d == SendingBack && NextOf(job) == DecideGate:
		return "its gate names no step to send the job back to"
	}
	return "it does not wait at a gate"
}

// WhoDecided takes the name of the person after the client cleaned it.
func WhoDecided(who string, decision tsunev1.GateDecision) string {
	if who == "" {
		who = "somebody"
	}
	switch decision {
	case tsunev1.GateDecision_GATE_DECISION_APPROVED:
		return who + " approved"
	case tsunev1.GateDecision_GATE_DECISION_DENIED:
		return who + " denied"
	case tsunev1.GateDecision_GATE_DECISION_SENT_BACK:
		return who + " sent the job back"
	case tsunev1.GateDecision_GATE_DECISION_TIMED_OUT:
		return "the gate timed out"
	}
	return who + " decided"
}
