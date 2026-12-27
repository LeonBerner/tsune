package jobwords

import (
	"fmt"
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

// StateWord says how a job stands, in one or two words that can start a line.
func StateWord(job *tsunev1.Job) string {
	switch job.GetState() {
	case tsunev1.JobState_JOB_STATE_QUEUED:
		return "Queued"
	case tsunev1.JobState_JOB_STATE_RUNNING:
		return "Running"
	case tsunev1.JobState_JOB_STATE_WAITING:
		return "Waiting"
	case tsunev1.JobState_JOB_STATE_PR_READY:
		if job.GetPullRequest().GetWaitsForChecks() {
			return "In checks"
		}
		return "PR ready"
	case tsunev1.JobState_JOB_STATE_DONE:
		return "Done"
	case tsunev1.JobState_JOB_STATE_FAILED:
		return "Failed"
	case tsunev1.JobState_JOB_STATE_CANCELLED:
		return "Cancelled"
	}
	return "Unknown"
}

// WhyItStands says what a job that asks nothing waits for, or how it ended. FailureOf names the step of a failure. The
// texts can hold escape sequences of an agent, as those of Asks.
func WhyItStands(page *tsunev1.GetJobResponse) (texts []string) {
	job := page.GetJob()
	if job.GetState() == tsunev1.JobState_JOB_STATE_QUEUED {
		for _, reason := range page.GetWait().GetReasons() {
			texts = append(texts, WaitReason(reason))
		}
	}
	why := reasonOf(page)
	if QuestionOf(job).Kind == Failed {
		_, why = FailureOf(page)
	}
	if why != "" {
		texts = append(texts, why)
	}
	if pull := job.GetPullRequest(); pull != nil {
		if stands := standsOf(pull); len(stands) > 0 {
			texts = append(texts, fmt.Sprintf("Pull request #%d: %s", pull.GetNumber(), strings.Join(stands, ", ")))
		}
		if page.GetHold() != "" {
			texts = append(texts, "On hold: "+page.GetHold())
		}
	}
	return texts
}
