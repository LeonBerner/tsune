package jobwords

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestEachStateOfAStepHasItsWord(t *testing.T) {
	seen := map[string]bool{}
	for number := range tsunev1.StepState_name {
		state := tsunev1.StepState(number)
		word := StepWord(state)
		unknown := state == tsunev1.StepState_STEP_STATE_UNSPECIFIED || state == tsunev1.StepState_STEP_STATE_UNKNOWN
		if (word == "unknown") != unknown || !unknown && seen[word] {
			t.Errorf("the word of %s is %q", state, word)
		}
		seen[word] = true
	}
	if word := StepWord(99); word != "unknown" {
		t.Errorf("the word for a state of a newer server is %q", word)
	}
}

func TestWhatAnApprovalStarts(t *testing.T) {
	jobs := func(count int) *tsunev1.GateTrigger {
		return &tsunev1.GateTrigger{Jobs: make([]*tsunev1.PlannedJob, count)}
	}
	for want, triggers := range map[string][]*tsunev1.GateTrigger{
		"":                                   {jobs(0), {Invalid: "no title"}},
		"An approval starts 1 job":           {jobs(1)},
		"An approval starts 5 jobs":          {jobs(2), jobs(3), {Invalid: "no title"}},
		"An approval starts jobs":            {{Missing: true}},
		"An approval starts at least 2 jobs": {jobs(2), {Missing: true}},
	} {
		if got := StartsOf(&tsunev1.Gate{Triggers: triggers}); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := StartsOf(nil); got != "" {
		t.Errorf("a job with no gate gives %q", got)
	}
}

func TestAFixedTriggerThatStartsNoJobNamesNoFile(t *testing.T) {
	text := TriggerText(&tsunev1.GateTrigger{Step: "deploy", Invalid: "missing required vars: target"})
	if !strings.Contains(text, "deploy") || !strings.Contains(text, "missing required vars: target") || strings.Contains(text, "file") || strings.Contains(text, " ,") {
		t.Errorf("the text is %q, want the step and the reason, and no file", text)
	}
}

func TestTheReasonOfAQuestion(t *testing.T) {
	const human = tsunev1.MergeDecision_MERGE_DECISION_HUMAN_REVIEW
	pull := func(judged *tsunev1.MergeGate) *tsunev1.Job {
		return &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_PR_READY, Group: tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON, PullRequest: &tsunev1.PullRequest{Number: 7}, MergeGate: judged}
	}
	hold := func(text string) *tsunev1.GetJobResponse { return &tsunev1.GetJobResponse{Hold: text} }
	failed := &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_FAILED, Group: tsunev1.JobGroup_JOB_GROUP_FAILED}
	over := &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_FAILED, Group: tsunev1.JobGroup_JOB_GROUP_FAILED, OverBudget: &tsunev1.OverBudget{Scope: "job", Unit: "usd", Limit: 5, Spent: 7}}
	overWork := &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_FAILED, Group: tsunev1.JobGroup_JOB_GROUP_FAILED, OverBudget: &tsunev1.OverBudget{Scope: "work", Unit: "usd", Limit: 5, Spent: 7, Step: "implement"}}
	gate := &tsunev1.Job{State: tsunev1.JobState_JOB_STATE_WAITING, Gate: &tsunev1.Gate{Message: "Read it.", WaitingSince: timestamppb.Now()}}
	broke := &tsunev1.GetJobResponse{Runs: []*tsunev1.Run{{FailedStep: "check", Steps: []*tsunev1.StepResult{{Name: "check", Error: "2 tests failed"}}}}}
	const noGate, red = "The pull request is ready. No merge gate judged it.", "Left open: the check build failed."
	for name, test := range map[string]struct {
		job   *tsunev1.Job
		page  *tsunev1.GetJobResponse
		known []string
		more  string
		has   bool
	}{
		"a failure before GetJob":                 {failed, nil, nil, "", true},
		"a failure":                               {failed, broke, nil, "2 tests failed", true},
		"a job over its budget":                   {over, broke, []string{"It spent 7 of 5 usd of the job budget"}, "", false},
		"a job over the budget of its work steps": {overWork, broke, []string{"It spent 7 of 5 usd of the budget that the work steps share at step implement"}, "", false},
		"a gate":                                   {gate, broke, []string{"Read it."}, "", false},
		"no merge gate, before GetJob":             {pull(nil), nil, nil, noGate, true},
		"no merge gate, and a hold":                {pull(nil), hold(red), nil, red, true},
		"no merge gate, and no hold":               {pull(nil), hold(""), nil, noGate, true},
		"a merge gate that wants a person":         {pull(&tsunev1.MergeGate{Decision: human, Reason: "It is odd."}), nil, []string{"It is odd."}, "", false},
		"a hold that quotes the merge gate":        {pull(&tsunev1.MergeGate{Decision: human, Reason: "It is odd."}), hold("Left open: merge gate requires human review (high risk): It is odd. https://forge.example/7"), []string{"It is odd."}, "", false},
		"a hold that quotes an approval with risk": {pull(&tsunev1.MergeGate{Decision: tsunev1.MergeDecision_MERGE_DECISION_APPROVE, Reason: "It is odd."}), hold("Left open: merge gate requires human review (medium risk): It is odd. https://forge.example/7"), []string{"It is odd."}, "", true},
		"a hold with the reason in another word":   {pull(&tsunev1.MergeGate{Decision: human, Reason: "ok"}), hold(`Left open: check "tokens" failed`), []string{"ok"}, `Left open: check "tokens" failed`, true},
		"a hold with another reason":               {pull(&tsunev1.MergeGate{Decision: human, Reason: "It is odd."}), hold(red), []string{"It is odd."}, red, true},
		"a merge gate that wants no person":        {pull(&tsunev1.MergeGate{Reason: "One file."}), nil, []string{"One file."}, "", true},
		"a merge gate with no reason, and a hold":  {pull(&tsunev1.MergeGate{Decision: human}), hold(red), []string{""}, red, true},
	} {
		got := WhyOf(test.job, test.page)
		if !slices.Equal(got.Known, test.known) || got.More != test.more || got.HasMore != test.has {
			t.Errorf("%s: got %+v, want %q, %q and %t", name, got, test.known, test.more, test.has)
		}
	}
}
