package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/decision"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	maxShownRuns   = 5
	labelWidth     = 14
	minWrappedText = 10
)

func newJobShowCommand(options *commandOptions) *cobra.Command {
	var server serverFlags
	var asJSON bool
	command := &cobra.Command{
		Use:   "show <job>",
		Short: "Show one job, and what you can do next",
		Long:  "Show how a job stands, what it waits for or why it failed, its last runs, and what you can do next. " + jobNameHelp,
		Args:  oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			found, err := findJob(command.Context(), options, server, args[0])
			if err != nil {
				return err
			}
			return printAnswer(options.stdout, asJSON, found.page, func(out io.Writer) {
				printJobPage(jobSheet{out: out, terminal: terminalColumns(options.stdout, usualColumns)}, found)
			})
		},
	}
	addJSONFlag(command, &asJSON)
	server.add(command, "API token that can read")
	return command
}

// jobSheet starts no line with text of a job, because that text could look like a line of Tsune.
type jobSheet struct {
	out      io.Writer
	terminal int
}

func (s jobSheet) lines(label, mark, text string) {
	for i, line := range s.wrap(text, labelWidth+len(mark)) {
		if i > 0 {
			label = ""
		}
		fmt.Fprintln(s.out, strings.TrimRight(fmt.Sprintf("%-*s%s%s", labelWidth, label, mark, line), " "))
	}
}

func (s jobSheet) wrap(text string, taken int) []string {
	if s.terminal == 0 {
		return []string{termtext.OneLine(text)}
	}
	return termtext.Wrap(termtext.OneLine(text), max(s.terminal-taken, minWrappedText))
}

func (s jobSheet) row(label, text string) {
	if text != "" {
		s.lines(label, "", text)
	}
}

// exact is for a URL or a command, which a person copies.
func (s jobSheet) exact(label, text string) {
	fmt.Fprintf(s.out, "%-*s%s\n", labelWidth, label, termtext.OneLine(text))
}

func (s jobSheet) quote(label, text string) {
	for line := range strings.SplitSeq(text, "\n") {
		s.lines(label, "| ", line)
		label = ""
	}
}

// said puts one line of text beside its label and who said it, and quotes more lines.
func (s jobSheet) said(label, who, text string) {
	text = strings.TrimRight(strings.TrimLeft(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n ")
	quoted := strings.Contains(text, "\n")
	switch {
	case who == "" && quoted:
		s.quote(label, text)
	case who == "" || text == "":
		s.row(label, who+text)
	case quoted:
		s.row(label, who+":")
		s.quote("", text)
	default:
		s.row(label, who+": "+text)
	}
}

func (s jobSheet) fact(fact jobwords.Fact) {
	switch fact.Kind {
	case jobwords.Exact:
		s.exact(fact.Label, fact.Text)
	case jobwords.Said:
		s.said(fact.Label, fact.Who, fact.Text)
	case jobwords.Quoted:
		s.quote(fact.Label, fact.Text)
	default:
		text := fact.Text
		if len(fact.Jobs) > 0 {
			text += ". --json shows the whole request of each job"
		}
		s.row(fact.Label, text)
		s.planned("| ", fact.Jobs)
	}
}

func (s jobSheet) planned(mark string, jobs []jobwords.PlannedJob) {
	for _, job := range jobs {
		s.lines("", mark, job.Text)
		s.planned(mark+"  ", job.Then)
	}
}

func printJobPage(sheet jobSheet, found foundJob) {
	runs := found.page.GetRuns()
	for _, fact := range jobwords.FactsOf(found.id, found.page) {
		sheet.fact(fact)
	}
	printRuns(sheet, runs)
	fmt.Fprintln(sheet.out)
	printNext(sheet, found)
	sheet.exact("Web app", found.webPage())
	if len(runs) > 0 {
		sheet.exact("Output", "tsune job log "+found.id+found.flags)
	}
}

func printRuns(sheet jobSheet, runs []*tsunev1.Run) {
	if len(runs) == 0 {
		return
	}
	const indent, runnerColumn = "  ", "RUNNER"
	shown := slices.Clone(runs)
	slices.Reverse(shown)
	shown = shown[:min(len(shown), maxShownRuns)]
	columns := []termtext.Column{{Name: "ID"}, {Name: "STATE"}, {Name: runnerColumn}, {Name: "STARTED"}}
	for _, run := range shown {
		for i, cell := range []string{run.GetId(), jobwords.RunState(run.GetState()), run.GetRunner(), jobwords.Time(run.GetStartedAt())} {
			columns[i].Cells = append(columns[i].Cells, cmp.Or(termtext.OneLine(cell), "-"))
		}
	}
	lines := termtext.Table{Columns: columns, Cut: runnerColumn, AtLeast: len(runnerColumn), LeftOut: []string{"STARTED", runnerColumn}, Terminal: max(sheet.terminal-len(indent), 0)}.Lines()
	fmt.Fprintln(sheet.out, "\nRuns, newest first")
	for i, run := range shown {
		fmt.Fprintln(sheet.out, indent+lines[i])
		if run.GetFailedStep() == "" {
			continue
		}
		for _, line := range sheet.wrap("failed at step "+run.GetFailedStep(), 2*len(indent)) {
			fmt.Fprintln(sheet.out, indent+indent+line)
		}
	}
	if more := len(runs) - len(shown); more > 0 {
		fmt.Fprintf(sheet.out, "%sand %d more, which --json shows\n", indent, more)
	}
}

func printNext(sheet jobSheet, found foundJob) {
	job, from := found.page.GetJob(), found.page.GetRerunFrom()
	canAllow := found.plane.revision < decision.AllowPush.Revision() || decision.StepOfHeldPushRuns(found.page)
	command := func(label, name, flag string) {
		sheet.exact(label, "tsune job "+name+" "+found.id+flag+found.flags)
	}
	switch next := jobwords.NextOf(job); next {
	case jobwords.DecideGateOrSendBack, jobwords.DecideGate:
		sheet.row("Next", "Decide about the gate. Each command shows what it is about, and asks first")
		command("Approve", "approve", "")
		command("Deny", "deny", "")
		if next == jobwords.DecideGateOrSendBack {
			command("Send back", "send-back", " --message -")
		}
	case jobwords.DecideHeldPush:
		if job.GetHeldPush().GetRunId() == "" {
			sheet.row("Next", "Run the job again. Then read what the push guard finds. Tsune held this push before an update, so nobody can allow it")
			break
		}
		if !canAllow && from == "" {
			sheet.row("Next", "Run the job again from its first step, without its saved change. Nobody can allow the held push now")
			break
		}
		if !canAllow {
			sheet.row("Next", "Run the job again from the step in its place, which keeps its change. Nobody can allow the held push now")
			break
		}
		sheet.row("Next", "Read what the push guard found. Then allow the push, or run the job again")
		command("Allow push", "rerun", " --allow-held-push")
	case jobwords.RunAgain:
		if len(found.page.GetRuns()) == 0 {
			sheet.row("Next", "Read the reason, and correct what you can. Then run the job again")
			break
		}
		sheet.row("Next", "Read the output. Then run the job again")
	case jobwords.ReviewPullRequest:
		sheet.row("Next", "Review the pull request, and merge it")
		if url := job.GetPullRequest().GetUrl(); url != "" {
			sheet.exact("Merge", termtext.OneLine(url))
		}
	}
	if job.GetState() == tsunev1.JobState_JOB_STATE_FAILED {
		label := "Run again"
		if from != "" {
			sheet.row(label, "Keeps the saved change:")
			sheet.exact("", found.rerun(from))
			label = ""
		}
		sheet.row(label, "From the start, without a saved change:")
		sheet.exact("", found.rerun(""))
	}
}
