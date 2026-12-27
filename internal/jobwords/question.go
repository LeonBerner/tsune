package jobwords

import (
	"cmp"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type QuestionKind int

const (
	// Look is for a job that waits for a person in a way that has no answer in a client.
	Look QuestionKind = iota
	Approve
	Merge
	AllowPush
	OverBudget
	Failed
)

// Word asks the question in one or two words.
func (k QuestionKind) Word() string {
	switch k {
	case Approve:
		return "Approve?"
	case Merge:
		return "Merge?"
	case AllowPush:
		return "Allow push?"
	case OverBudget:
		return "Over budget"
	case Failed:
		return "Failed"
	}
	return "Look"
}

// Question is what a job asks a person now. Two of one job are equal only if the job asks nothing new.
type Question struct {
	Kind QuestionKind
	// Value tells two questions of the same kind apart.
	Value string
}

// QuestionOf is for a job of the inbox.
func QuestionOf(job *tsunev1.Job) Question {
	changed := instant(job.GetUpdatedAt())
	switch NextOf(job) {
	case DecideGate, DecideGateOrSendBack:
		return Question{Approve, job.GetGate().GetRunId()}
	case ReviewPullRequest:
		pull := job.GetPullRequest()
		return Question{Merge, fmt.Sprintf("%d since %s", pull.GetNumber(), instant(pull.GetStateChangedAt()))}
	case DecideHeldPush:
		return Question{AllowPush, changed}
	case RunAgain:
		if job.GetOverBudget() != nil {
			return Question{OverBudget, changed}
		}
		return Question{Failed, changed}
	}
	return Question{Look, changed}
}

func instant(at *timestamppb.Timestamp) string {
	return fmt.Sprintf("%d.%09d", at.GetSeconds(), at.GetNanos())
}

// Asks can hold escape sequences of an agent, so pass each line through termtext.OneLine before you print it.
func Asks(job *tsunev1.Job) []string {
	switch QuestionOf(job).Kind {
	case Approve:
		return []string{job.GetGate().GetMessage()}
	case Merge:
		if job.GetMergeGate() == nil {
			return []string{"The pull request is ready. No merge gate judged it."}
		}
		return []string{job.GetMergeGate().GetReason()}
	case AllowPush:
		return job.GetHeldPush().GetFindings()
	case OverBudget:
		return []string{"It " + spentOf(job.GetOverBudget())}
	case Look:
		return []string{"There is nothing to answer here."}
	}
	return nil
}

// Why is the reason of a question, and its texts can hold escape sequences of an agent, as those of Asks.
type Why struct {
	// Known comes from the list of jobs.
	Known []string
	// More comes from GetJob, and before that it can have a text that GetJob replaces.
	More string
	// HasMore says that More can have a text, so a client can keep a place for it.
	HasMore bool
}

// WhyOf takes a nil page for a job that GetJob did not give yet.
func WhyOf(job *tsunev1.Job, page *tsunev1.GetJobResponse) Why {
	asks := Asks(job)
	switch QuestionOf(job).Kind {
	case Failed:
		_, why := FailureOf(page)
		return Why{More: why, HasMore: true}
	case Merge:
		judged, hold := job.GetMergeGate(), page.GetHold()
		if judged == nil {
			return Why{More: cmp.Or(hold, strings.Join(asks, "\n")), HasMore: true}
		}
		// This is the form in which gateBlocker of internal/ship quotes the merge gate.
		quote := strings.TrimRight(judged.GetReason(), ". ")
		if quote != "" && strings.Contains(hold, "): "+quote) {
			hold = ""
		}
		return Why{Known: asks, More: hold, HasMore: hold != "" || judged.GetDecision() != tsunev1.MergeDecision_MERGE_DECISION_HUMAN_REVIEW}
	}
	return Why{Known: asks}
}

// Risk is empty when the merge gate named none.
func Risk(risk tsunev1.MergeRisk) string {
	switch risk {
	case tsunev1.MergeRisk_MERGE_RISK_UNSPECIFIED:
		return ""
	case tsunev1.MergeRisk_MERGE_RISK_LOW:
		return "Low risk"
	case tsunev1.MergeRisk_MERGE_RISK_MEDIUM:
		return "Medium risk"
	case tsunev1.MergeRisk_MERGE_RISK_HIGH:
		return "High risk"
	}
	return "Unknown risk"
}
