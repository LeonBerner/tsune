package cli

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/decision"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	listMark      = "  | "
	listIndent    = "  "
	maxShownDepth = 6
	shortCommit   = 7
)

// questionLine has no text of others, so nobody else can write a part of the question.
func questionLine(jobID string, question *decision.Question) string {
	switch question.Kind {
	case decision.Approve:
		return "Approve the gate of " + jobID + "?"
	case decision.Deny:
		return "Deny the gate of " + jobID + "?"
	case decision.SendBack:
		return "Send " + jobID + " back?"
	case decision.Merge:
		return fmt.Sprintf("Merge #%d of %s?", question.Page.GetJob().GetPullRequest().GetNumber(), jobID)
	}
	return "Allow the push of " + jobID + "?"
}

func printQuestion(out io.Writer, found foundJob, question *decision.Question, budget runnerv1.Budget) {
	var page strings.Builder
	sheet := jobSheet{out: &page, terminal: terminalColumns(out, usualColumns)}
	job := question.Page.GetJob()
	sheet.row("Title", job.GetTitle())
	switch question.Kind {
	case decision.Merge:
		sheet.merge(question)
	case decision.AllowPush:
		sheet.heldPush(job.GetHeldPush())
	default:
		sheet.gate(question)
	}
	sheet.gap()
	sheet.copied("Job", found.id)
	if question.Kind != decision.Merge {
		sheet.copied("Run", question.Read)
	}
	sheet.row("Repository", job.GetRepository())
	sheet.copied("Web app", found.webPage())
	sheet.gap()
	sheet.row("If yes", ifYes(question))
	if !budget.IsZero() {
		sheet.row("New budget", budget.String()+"."+otherLimit(budget))
	}
	fmt.Fprint(out, page.String())
}

func ifYes(question *decision.Question) string {
	job := question.Page.GetJob()
	switch question.Kind {
	case decision.Approve:
		return "The job goes on with the step after the gate"
	case decision.Deny:
		return "The job ends as cancelled, and does no later step"
	case decision.SendBack:
		return "The job runs again from step " + job.GetGate().GetSendBackTo() + ", which reads your message"
	case decision.Merge:
		return fmt.Sprintf("If the forge allows it, Tsune merges it, and says so on #%d", job.GetPullRequest().GetNumber())
	}
	return "The job runs again from step " + job.GetHeldPush().GetStep() + ", and pushes the change"
}

func (s jobSheet) gap() { fmt.Fprintln(s.out) }

// copied puts a text that does not fit beside its label on a line of its own.
func (s jobSheet) copied(label, text string) {
	text = termtext.OneLine(text)
	if !s.fits(strings.Repeat(" ", labelWidth) + text) {
		if label != "" {
			fmt.Fprintln(s.out, label)
		}
		fmt.Fprintln(s.out, listIndent+text)
		return
	}
	s.exact(label, text)
}

// item indents the later lines of a long text, so that none of them looks like the next item.
func (s jobSheet) item(depth int, text string) { s.itemBelow(depth, "", text) }

// itemBelow puts the text on the lines below its head when both do not fit on one line.
func (s jobSheet) itemBelow(depth int, head, text string) {
	mark := listMark + strings.Repeat(listIndent, min(depth, maxShownDepth))
	lines := []string{head + termtext.OneLine(text)}
	if !s.fits(mark + lines[0]) {
		lines = s.wrap(text, len(mark)+len(listIndent))
		if head != "" {
			lines = slices.Insert(lines, 0, head)
		}
	}
	for i, line := range lines {
		if i > 0 {
			line = listIndent + line
		}
		fmt.Fprintln(s.out, strings.TrimRight(mark+line, " "))
	}
}

func (s jobSheet) fits(line string) bool {
	return s.terminal == 0 || termtext.Width(line) <= s.terminal
}

func (s jobSheet) gate(question *decision.Question) {
	gate := question.Page.GetJob().GetGate()
	s.said("Gate", gate.GetStep(), gate.GetMessage())
	if details := strings.TrimRight(gate.GetDetails(), "\r\n "); details != "" {
		s.quote("", details)
	}
	if gate.GetTimeoutAt() != nil {
		s.row("Times out", jobwords.Time(gate.GetTimeoutAt()))
	}
	s.gap()
	s.change(question.Change)
	if question.Kind != decision.Approve || len(gate.GetTriggers()) == 0 {
		return
	}
	s.gap()
	for _, trigger := range gate.GetTriggers() {
		s.row("Starts", jobwords.TriggerText(trigger))
		s.plannedInFull(0, "", trigger.GetJobs())
	}
}

func (s jobSheet) change(change *tsunev1.GetGateChangeResponse) {
	commits, uncommitted := change.GetCommits(), change.GetUncommitted()
	if len(commits) == 0 && len(uncommitted) == 0 {
		s.row("Change", "No file changed")
	} else {
		s.row("Change", "The files below. Read their lines in the web app")
	}
	if start := change.GetStart(); start != nil {
		s.row("Work start", workStartText(start))
	}
	for _, commit := range commits {
		s.row("Commit", short(commit.GetSha())+" "+commit.GetSubject())
		if len(commit.GetParents()) == 0 {
			s.files(commit.GetFiles(), "It changes no file")
		}
		for _, parent := range commit.GetParents() {
			against := "against " + short(parent.GetSha())
			if parent.GetBaseBranch() != "" {
				against += ", a commit of " + parent.GetBaseBranch()
			}
			s.row("", against)
			s.files(parent.GetFiles(), "The merge has the same files as this commit. It keeps nothing of the other side")
		}
	}
	if len(uncommitted) > 0 {
		s.row("Not committed", counted(len(uncommitted), "file"))
		s.files(uncommitted, "")
	}
}

func workStartText(start *tsunev1.WorkStart) string {
	branch := cmp.Or(start.GetBaseBranch(), "the base branch")
	switch {
	case start.GetSha() == "":
		return "The work has no history in common with " + branch + ". Its files replace all files of it"
	case start.GetBehind() == 0:
		return short(start.GetSha()) + ", which is behind " + branch
	}
	return fmt.Sprintf("%s, which is %s behind %s", short(start.GetSha()), counted(int(start.GetBehind()), "commit"), branch)
}

func counted(count int, what string) string {
	if count == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", count, what)
}

func short(commit string) string {
	characters := []rune(commit)
	return string(characters[:min(len(characters), shortCommit)])
}

func (s jobSheet) files(files []*tsunev1.FileChange, none string) {
	if len(files) == 0 {
		s.item(0, none)
		return
	}
	sizes, widest := make([]string, len(files)), 0
	for i, file := range files {
		sizes[i] = sizeOf(file)
		widest = max(widest, len(sizes[i]))
	}
	for i, file := range files {
		path := file.GetPath()
		if old := file.GetOldPath(); old != "" && old != path {
			path = old + " -> " + path
		}
		s.itemBelow(0, fmt.Sprintf("%-8s  %-*s  ", jobwords.Enum(file.GetKind(), "FILE_CHANGE_KIND_"), widest, sizes[i]), path)
	}
}

func sizeOf(file *tsunev1.FileChange) string {
	if file.GetBinary() {
		return "binary"
	}
	added, removed := 0, 0
	for _, hunk := range file.GetHunks() {
		for _, line := range hunk.GetLines() {
			switch {
			case strings.HasPrefix(line, "+"):
				added++
			case strings.HasPrefix(line, "-"):
				removed++
			}
		}
	}
	return fmt.Sprintf("+%d -%d", added, removed)
}

func (s jobSheet) plannedInFull(depth int, when string, jobs []*tsunev1.PlannedJob) {
	for _, job := range jobs {
		s.item(depth, when+job.GetRepo())
		if job.GetTitle() != "" {
			s.item(depth+1, "title: "+job.GetTitle())
		}
		if job.GetPipeline() != "" {
			s.item(depth+1, "pipeline: "+job.GetPipeline())
		}
		for _, name := range slices.Sorted(maps.Keys(job.GetVars())) {
			s.item(depth+1, "input: "+name+"="+job.GetVars()[name])
		}
		for line := range strings.SplitSeq(strings.TrimSpace(job.GetPrompt()), "\n") {
			s.item(depth+1, "> "+line)
		}
		s.plannedInFull(depth+1, "when its pull request opens: ", job.GetOnPr())
		s.plannedInFull(depth+1, "when its pull request merges: ", job.GetOnMerge())
	}
}

func (s jobSheet) merge(question *decision.Question) {
	job := question.Page.GetJob()
	pull, gate := job.GetPullRequest(), job.GetMergeGate()
	s.row("Pull request", fmt.Sprintf("#%d", pull.GetNumber()))
	if pull.GetUrl() != "" {
		s.copied("", pull.GetUrl())
	}
	s.copied("Commit", question.Read)
	s.row("Files", "This command does not show them. Read them in the pull request")
	s.gap()
	s.said("Merge gate", cmp.Or(jobwords.Risk(gate.GetRisk()), "It names no risk"), gate.GetReason())
	s.said("On hold", "", question.Page.GetHold())
}

func (s jobSheet) heldPush(held *tsunev1.HeldPush) {
	s.row("Held push", "The push guard held the push of step "+held.GetStep()+":")
	for _, finding := range held.GetFindings() {
		s.item(0, finding)
	}
	s.row("Secrets", "If a finding is a secret, revoke it. A pushed secret stays in the history of the forge")
	s.row("Change", "This command does not show it. Read it in the web app")
}
