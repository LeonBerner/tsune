package jobwords

import (
	"cmp"
	"fmt"
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type Kind int

const (
	Plain Kind = iota
	// Exact is a text that a person copies, so no client cuts it or breaks it into lines.
	Exact
	// Said is the text of a step, an agent or a person, and Who names them.
	Said
	// Quoted has the lines of such a text as they are.
	Quoted
)

// Fact is one thing to know about a job. A fact with no label belongs to the one before it. Its texts, also Who
// and those of Jobs, can hold escape sequences of an agent. So pass each line through termtext.OneLine, and start no line
// of the screen with it.
type Fact struct {
	Label string
	Kind  Kind
	Who   string
	Text  string
	Jobs  []PlannedJob
}

// PlannedJob is a job that an approval starts, and Then has the jobs that follow it.
type PlannedJob struct {
	Text string
	Then []PlannedJob
}

type facts []Fact

func (f *facts) plain(label, text string) {
	if text != "" {
		*f = append(*f, Fact{Label: label, Text: text})
	}
}

func (f *facts) said(label, who, text string) {
	if who != "" || text != "" {
		*f = append(*f, Fact{Label: label, Kind: Said, Who: who, Text: text})
	}
}

// FactsOf says how a job stands, in the order in which a person reads it. The ID is the one that the client asked for.
func FactsOf(jobID string, page *tsunev1.GetJobResponse) []Fact {
	job := page.GetJob()
	var all facts
	all.plain("Title", job.GetTitle())
	all = append(all, Fact{Label: "Job", Kind: Exact, Text: jobID})
	all.plain("State", stateAndGroup(job))
	all.gate(job)
	if job.GetState() == tsunev1.JobState_JOB_STATE_FAILED {
		all.failure(page)
	}
	for _, reason := range page.GetWait().GetReasons() {
		all.plain("Waits", WaitReason(reason))
	}
	if at := page.GetWait().GetFailsAt(); at != nil {
		all.plain("Fails at", Time(at)+", if no runner takes it before")
	}
	all.pullRequest(page)
	all.plain("Repository", job.GetRepository())
	all.plain("Pipeline", job.GetPipeline())
	started := Time(job.GetCreatedAt())
	if job.GetCreatedBy() != "" {
		started += " by " + job.GetCreatedBy()
	}
	if job.GetSource() != "" {
		started += ", from " + job.GetSource()
	}
	all.plain("Started", started)
	if figures := page.GetFigures(); figures != nil && figures.CostUsd != nil {
		all.plain("Cost", fmt.Sprintf("$%.2f", figures.GetCostUsd()))
	}
	return all
}

func stateAndGroup(job *tsunev1.Job) string {
	state, group := State(job.GetState()), Group(job.GetGroup())
	if state == group {
		return state
	}
	return state + " (" + group + ")"
}

func (f *facts) gate(job *tsunev1.Job) {
	gate := job.GetGate()
	switch {
	case waitsAtGate(job):
		f.said("Gate", gate.GetStep(), gate.GetMessage())
		if gate.GetDetails() != "" {
			*f = append(*f, Fact{Kind: Quoted, Text: strings.TrimRight(gate.GetDetails(), "\r\n ")})
		}
		if gate.GetTimeoutAt() != nil {
			f.plain("Times out", Time(gate.GetTimeoutAt()))
		}
		*f = append(*f, TriggersOf(gate)...)
	case gate.GetDecision() != tsunev1.GateDecision_GATE_DECISION_UNSPECIFIED:
		f.said("Gate", decisionText(gate), gate.GetReason())
	}
}

func decisionText(gate *tsunev1.Gate) string {
	decided := strings.ReplaceAll(Enum(gate.GetDecision(), "GATE_DECISION_"), "_", " ")
	if gate.GetDecidedBy() != "" {
		decided += " by " + gate.GetDecidedBy()
	}
	return decided
}

// TriggersOf says which jobs start after an approval.
func TriggersOf(gate *tsunev1.Gate) (all []Fact) {
	for _, trigger := range gate.GetTriggers() {
		all = append(all, Fact{Label: "Starts", Text: TriggerText(trigger), Jobs: planned("", trigger.GetJobs())})
	}
	return all
}

// TriggerText can hold escape sequences of an agent, so pass it through termtext.OneLine, and start no line of the screen with it.
func TriggerText(trigger *tsunev1.GateTrigger) string {
	step := "step " + trigger.GetStep()
	switch {
	case trigger.GetMissing():
		return step + ": this " + GateCannotShow(trigger)
	case trigger.GetInvalid() != "":
		return "after an approval, " + step + " starts no job: " + trigger.GetInvalid()
	}
	return "after an approval, " + step + " starts " + countedJobs(len(trigger.GetJobs()))
}

func GateCannotShow(trigger *tsunev1.GateTrigger) string {
	return "gate cannot show the jobs of " + trigger.GetFrom() + ", because the file is written after it"
}

func planned(when string, jobs []*tsunev1.PlannedJob) (all []PlannedJob) {
	for _, job := range jobs {
		request, _, _ := strings.Cut(strings.TrimSpace(job.GetPrompt()), "\n")
		text := when + job.GetRepo() + ": " + cmp.Or(job.GetTitle(), request)
		if job.GetPipeline() != "" {
			text += " (" + job.GetPipeline() + ")"
		}
		all = append(all, PlannedJob{Text: text, Then: append(
			planned("then, when its pull request opens, ", job.GetOnPr()),
			planned("then, when it merges, ", job.GetOnMerge())...)})
	}
	return all
}

func (f *facts) failure(page *tsunev1.GetJobResponse) {
	job := page.GetJob()
	if over := job.GetOverBudget(); over != nil {
		f.plain("Over budget", spentOf(over))
	}
	if held := job.GetHeldPush(); held != nil {
		f.said("Held push", "step "+held.GetStep(), strings.Join(held.GetFindings(), "\n"))
	}
	where, why := FailureOf(page)
	if where != "" {
		where = "step " + where
	}
	f.said("Failed", where, why)
}

func spentOf(over *tsunev1.OverBudget) string {
	where := ""
	if over.GetStep() != "" {
		where = " at step " + over.GetStep()
	}
	budget := over.GetScope() + " budget"
	if over.GetScope() == "work" {
		budget = "budget that the work steps share"
	}
	return fmt.Sprintf("spent %g of %g %s of the %s%s", over.GetSpent(), over.GetLimit(), over.GetUnit(), budget, where)
}

func (f *facts) pullRequest(page *tsunev1.GetJobResponse) {
	if pull := page.GetJob().GetPullRequest(); pull != nil {
		*f = append(*f, Fact{Label: "Pull request", Kind: Exact, Text: pullRequestText(pull)})
		f.said("On hold", "", page.GetHold())
	}
}

func standsOf(pull *tsunev1.PullRequest) (stands []string) {
	if pull.GetMergedBy() != "" {
		stands = append(stands, "merged by "+pull.GetMergedBy())
	} else if pull.GetState() != tsunev1.PullRequestState_PULL_REQUEST_STATE_UNSPECIFIED {
		stands = append(stands, Enum(pull.GetState(), "PULL_REQUEST_STATE_"))
	}
	if pull.GetWaitsForChecks() {
		stands = append(stands, "waits for its checks")
	}
	return stands
}

func pullRequestText(pull *tsunev1.PullRequest) string {
	stands := standsOf(pull)
	shown := cmp.Or(pull.GetUrl(), fmt.Sprintf("#%d", pull.GetNumber()))
	if len(stands) > 0 {
		shown += " (" + strings.Join(stands, ", ") + ")"
	}
	return shown
}
