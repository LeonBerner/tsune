package jobwords

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

func at(minute int) *timestamppb.Timestamp {
	return timestamppb.New(time.Date(2026, 12, 26, 12, minute, 0, 0, time.UTC))
}

func jobsOfTheInbox() map[string]*tsunev1.Job {
	passed := &tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED}
	pull := &tsunev1.PullRequest{Number: 212, StateChangedAt: at(2), State: tsunev1.PullRequestState_PULL_REQUEST_STATE_OPEN}
	const needsPerson, failedGroup = tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON, tsunev1.JobGroup_JOB_GROUP_FAILED
	return map[string]*tsunev1.Job{
		"a gate":                                    {State: tsunev1.JobState_JOB_STATE_WAITING, Group: needsPerson, UpdatedAt: at(3), Gate: &tsunev1.Gate{Step: "approve", RunId: "r_1"}},
		"a pull request":                            {State: tsunev1.JobState_JOB_STATE_PR_READY, Group: needsPerson, UpdatedAt: at(3), PullRequest: pull},
		"a pull request after a gate":               {State: tsunev1.JobState_JOB_STATE_PR_READY, Group: needsPerson, UpdatedAt: at(3), PullRequest: pull, Gate: passed},
		"a pull request of an eval":                 {State: tsunev1.JobState_JOB_STATE_PR_READY, Group: needsPerson, UpdatedAt: at(3), PullRequest: pull, Source: record.OriginEval},
		"a held push":                               {State: tsunev1.JobState_JOB_STATE_FAILED, Group: failedGroup, UpdatedAt: at(3), HeldPush: &tsunev1.HeldPush{Step: "publish"}},
		"a job over its budget":                     {State: tsunev1.JobState_JOB_STATE_FAILED, Group: failedGroup, UpdatedAt: at(3), OverBudget: &tsunev1.OverBudget{Unit: "usd"}},
		"a held push of a job over its budget":      {State: tsunev1.JobState_JOB_STATE_FAILED, Group: failedGroup, UpdatedAt: at(3), HeldPush: &tsunev1.HeldPush{}, OverBudget: &tsunev1.OverBudget{}},
		"a failure":                                 {State: tsunev1.JobState_JOB_STATE_FAILED, Group: failedGroup, UpdatedAt: at(3)},
		"a failure after a gate and a pull request": {State: tsunev1.JobState_JOB_STATE_FAILED, Group: failedGroup, UpdatedAt: at(3), Gate: passed, PullRequest: pull},
		"a job of a newer server":                   {State: 99, Group: needsPerson, UpdatedAt: at(3)},
	}
}

func TestTheQuestionOfAJobHasAWord(t *testing.T) {
	jobs := jobsOfTheInbox()
	for name, word := range map[string]string{
		"a gate":                                    "Approve?",
		"a pull request":                            "Merge?",
		"a pull request after a gate":               "Merge?",
		"a pull request of an eval":                 "Look",
		"a held push":                               "Allow push?",
		"a held push of a job over its budget":      "Allow push?",
		"a job over its budget":                     "Over budget",
		"a failure":                                 "Failed",
		"a failure after a gate and a pull request": "Failed",
		"a job of a newer server":                   "Look",
	} {
		if got := QuestionOf(jobs[name]).Kind.Word(); got != word {
			t.Errorf("%s has the word %q, want %q", name, got, word)
		}
	}
}

func TestAQuestionStaysTheSameUntilTheJobAsksSomethingNew(t *testing.T) {
	for name, change := range map[string]struct {
		job  string
		by   func(job *tsunev1.Job)
		asks bool
	}{
		"nothing changed at a gate":              {"a gate", func(*tsunev1.Job) {}, false},
		"the texts of a gate changed":            {"a gate", func(job *tsunev1.Job) { job.Title, job.Gate.Message, job.UpdatedAt = "new", "new", at(9) }, false},
		"the gate of another run":                {"a gate", func(job *tsunev1.Job) { job.Gate.RunId = "r_2" }, true},
		"nothing changed at a pull request":      {"a pull request", func(*tsunev1.Job) {}, false},
		"the merge gate judged a pull request":   {"a pull request", func(job *tsunev1.Job) { job.MergeGate, job.UpdatedAt = &tsunev1.MergeGate{Reason: "new"}, at(9) }, false},
		"another pull request":                   {"a pull request", func(job *tsunev1.Job) { job.PullRequest.Number = 213 }, true},
		"a pull request that became ready again": {"a pull request", func(job *tsunev1.Job) { job.PullRequest.StateChangedAt = at(9) }, true},
		"nothing changed after a failure":        {"a failure", func(*tsunev1.Job) {}, false},
		"it failed again":                        {"a failure", func(job *tsunev1.Job) { job.UpdatedAt = at(9) }, true},
		"it held a push again":                   {"a held push", func(job *tsunev1.Job) { job.UpdatedAt = at(9) }, true},
		"it went over its budget again":          {"a job over its budget", func(job *tsunev1.Job) { job.UpdatedAt = at(9) }, true},
		"a failure in place of a held push":      {"a held push", func(job *tsunev1.Job) { job.HeldPush = nil }, true},
		"a pull request in place of a gate": {"a gate", func(job *tsunev1.Job) {
			job.State, job.PullRequest, job.Gate.Decision = tsunev1.JobState_JOB_STATE_PR_READY, &tsunev1.PullRequest{Number: 1}, tsunev1.GateDecision_GATE_DECISION_APPROVED
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			before := jobsOfTheInbox()[change.job]
			after := proto.CloneOf(before)
			change.by(after)
			if asks := QuestionOf(after) != QuestionOf(before); asks != change.asks {
				t.Errorf("the question changed from %+v to %+v, want a new one: %t", QuestionOf(before), QuestionOf(after), change.asks)
			}
		})
	}
}

func TestAQuestionWithMissingFieldsIsNoCrash(t *testing.T) {
	for _, job := range []*tsunev1.Job{
		nil, {}, {State: tsunev1.JobState_JOB_STATE_WAITING}, {State: tsunev1.JobState_JOB_STATE_WAITING, Gate: &tsunev1.Gate{}},
		{State: tsunev1.JobState_JOB_STATE_PR_READY, PullRequest: &tsunev1.PullRequest{}}, {State: tsunev1.JobState_JOB_STATE_FAILED},
	} {
		if QuestionOf(job) != QuestionOf(proto.CloneOf(job)) || QuestionOf(job).Kind.Word() == "" {
			t.Errorf("the question of %v is %+v with the word %q, want one word and the same question each time", job, QuestionOf(job), QuestionOf(job).Kind.Word())
		}
	}
}
