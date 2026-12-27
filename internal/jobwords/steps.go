package jobwords

import (
	"fmt"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

// StepWord says where a step is, in one or two words.
func StepWord(state tsunev1.StepState) string {
	switch state {
	case tsunev1.StepState_STEP_STATE_PENDING:
		return "to come"
	case tsunev1.StepState_STEP_STATE_RUNNING:
		return "works"
	case tsunev1.StepState_STEP_STATE_SUCCEEDED:
		return "passed"
	case tsunev1.StepState_STEP_STATE_FAILED:
		return "failed"
	case tsunev1.StepState_STEP_STATE_SKIPPED:
		return "skipped"
	case tsunev1.StepState_STEP_STATE_WAITING:
		return "waits"
	case tsunev1.StepState_STEP_STATE_APPROVED:
		return "approved"
	case tsunev1.StepState_STEP_STATE_DENIED:
		return "denied"
	case tsunev1.StepState_STEP_STATE_TIMED_OUT:
		return "timed out"
	case tsunev1.StepState_STEP_STATE_CANCELLED:
		return "cancelled"
	case tsunev1.StepState_STEP_STATE_HELD:
		return "held"
	}
	return "unknown"
}

// StartsOf says how many jobs an approval starts. It is empty when it starts none.
func StartsOf(gate *tsunev1.Gate) string {
	jobs, unclear := 0, false
	for _, trigger := range gate.GetTriggers() {
		jobs += len(trigger.GetJobs())
		unclear = unclear || trigger.GetMissing() || trigger.GetInvalid() != ""
	}
	switch {
	case unclear && jobs == 0:
		return "An approval starts jobs"
	case unclear:
		return "An approval starts at least " + countedJobs(jobs)
	case jobs == 0:
		return ""
	}
	return "An approval starts " + countedJobs(jobs)
}

func countedJobs(count int) string {
	if count == 1 {
		return "1 job"
	}
	return fmt.Sprintf("%d jobs", count)
}
