package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/proto"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/decision"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	runFlag    = "run"
	commitFlag = "commit"

	// The control plane cuts a longer reason, and refuses a longer message.
	maxReasonBytes  = 1024
	maxMessageBytes = 4096
)

var startOfCommit = regexp.MustCompile(fmt.Sprintf(`^[0-9a-fA-F]{%d,64}$`, decision.ShortestCommit))

type decisionCall struct {
	kind   decision.Kind
	server serverFlags
	sure   confirmation
	asJSON bool
	// read is the run or the commit that the person read before this call, or empty.
	read   string
	text   string
	budget runnerv1.Budget
}

func newJobApproveCommand(options *commandOptions) *cobra.Command {
	return newGateAnswerCommand(options, decision.Approve, "approve", "Approve the gate where a job waits",
		"Approve the gate where a job waits. The job then goes on with the step after the gate.\n\n"+
			"The command shows the files that changed, but not their lines. It can leave out a job that a later step starts.")
}

func newJobDenyCommand(options *commandOptions) *cobra.Command {
	return newGateAnswerCommand(options, decision.Deny, "deny", "Deny the gate where a job waits, which ends the job",
		"Deny the gate where a job waits. The job then ends as cancelled.")
}

func newGateAnswerCommand(options *commandOptions, kind decision.Kind, name, short, long string) *cobra.Command {
	call := &decisionCall{kind: kind}
	command := &cobra.Command{
		Use:   name + " <job>",
		Short: short,
		Long:  long + "\n\n" + decisionHelp(showsAndAsks, runFlag),
		Args:  oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			if err := call.checkRead(command, runFlag); err != nil {
				return err
			}
			switch reason := call.text; {
			case !utf8.ValidString(reason):
				return wrongUse(errors.New("the reason is not UTF-8 text"))
			case len(strings.TrimSpace(reason)) > maxReasonBytes:
				return wrongUse(fmt.Errorf("the reason has more than %d bytes", maxReasonBytes))
			}
			return call.run(command.Context(), options, args[0])
		},
	}
	command.Flags().StringVar(&call.text, "reason", "", fmt.Sprintf("why you decide this, at most %d bytes. The job keeps it", maxReasonBytes))
	call.addFlags(command)
	command.Flags().StringVar(&call.read, runFlag, "", "the run that you read, by its whole ID")
	return command
}

func newJobSendBackCommand(options *commandOptions) *cobra.Command {
	call := &decisionCall{kind: decision.SendBack}
	var message string
	command := &cobra.Command{
		Use:   "send-back <job>",
		Short: "Send a job back from its gate, with a message",
		Long: "Send a job back from the gate where it waits. The job runs again from an earlier step, which reads your message, and then it reaches the gate again. " +
			"To write a comment on a line, use the web app.\n\n" +
			"Tsune stores the message, and each person who can read the repository can read it. Do not put a secret in it.\n\n" + decisionHelp(showsAndAsks, runFlag),
		Args: oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			ctx := command.Context()
			if !command.Flags().Changed(messageName) {
				return wrongUse(errors.New("say what the job must change: --message with a text in quotes, or --message - for stdin"))
			}
			if err := call.checkRead(command, runFlag); err != nil {
				return err
			}
			if err := call.sure.check(options, call.asJSON); err != nil {
				return err
			}
			text, err := textSource{name: messageName, argument: &message}.read(ctx, options)
			if err != nil {
				return err
			}
			if len(strings.TrimSpace(text)) > maxMessageBytes {
				return wrongUse(fmt.Errorf("the message has more than %d bytes", maxMessageBytes))
			}
			call.text = text
			return call.run(ctx, options, args[0])
		},
	}
	command.Flags().StringVar(&message, messageName, "", fmt.Sprintf("what the job must change, at most %d bytes, or - to read it from stdin", maxMessageBytes))
	call.addFlags(command)
	command.Flags().StringVar(&call.read, runFlag, "", "the run that you read, by its whole ID")
	return command
}

func newJobMergeCommand(options *commandOptions) *cobra.Command {
	call := &decisionCall{kind: decision.Merge}
	command := &cobra.Command{
		Use:   "merge <job>",
		Short: "Merge the pull request of a job",
		Long: "Merge the pull request of a job, at the commit that the merge gate judged. The rules of the forge still hold.\n\n" +
			"The command does not show the files of the pull request. Read them on the forge first.\n\n" + decisionHelp(showsAndAsks, commitFlag),
		Args: oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			if err := call.checkRead(command, commitFlag); err != nil {
				return err
			}
			return call.run(command.Context(), options, args[0])
		},
	}
	call.addFlags(command)
	command.Flags().StringVar(&call.read, commitFlag, "", fmt.Sprintf("the commit that you read, by its ID or at least the first %d characters of it", decision.ShortestCommit))
	return command
}

const showsAndAsks = "The command shows what you decide about, and asks first."

func decisionHelp(opening, flag string) string {
	return opening + fmt.Sprintf(" Your answer counts only for the %[1]s that it shows. If the job moves on before you answer, nothing changes.\n\n"+
		"In a script, give --yes, and --%[1]s with the %[1]s that you read. Without --%[1]s, the answer is for the %[1]s that the command finds, and possibly nobody read that one.\n\n", flag) + jobNameHelp
}

func (d *decisionCall) addFlags(command *cobra.Command) {
	d.sure.add(command)
	addJSONFlag(command, &d.asJSON)
	d.server.add(command, runsJobs)
}

func (d *decisionCall) checkRead(command *cobra.Command, flag string) error {
	switch {
	case !command.Flags().Changed(flag):
		return nil
	case d.read == "":
		return wrongUse(fmt.Errorf("--%s is empty. Give the %s that you read", flag, flag))
	case flag == commitFlag && !startOfCommit.MatchString(d.read):
		return wrongUse(fmt.Errorf("--commit must be the ID of a commit, or at least the first %d characters of it", decision.ShortestCommit))
	}
	return nil
}

func (d *decisionCall) run(ctx context.Context, options *commandOptions, name string) error {
	if err := d.sure.check(options, d.asJSON); err != nil {
		return err
	}
	found, err := findJobID(ctx, options, d.server, name, d.kind.Revision())
	if err != nil {
		return err
	}
	question, err := decision.Ask(ctx, found.client(), found.id, d.kind)
	if err != nil {
		return notAsked(found, d.kind, err)
	}
	found.page = question.Page
	if d.read != "" {
		if err := question.Names(d.read); err != nil {
			return found.refused(refusal("you read %s, but the job now asks about %s. Read it again before you decide. To see it, use %s",
				termtext.OneLine(d.read), termtext.OneLine(question.Read), found.show()))
		}
	}
	printQuestion(options.stderr, found, question, d.budget)
	if err := d.sure.ask(ctx, options, "\n"+questionLine(found.id, question)); err != nil {
		return err
	}
	answer, err := question.Send(ctx, found.client(), decision.Answer{Text: d.text, Budget: budgetMessage(d.budget)})
	if known, ok := errors.AsType[*failure](err); ok && known.kind == refused {
		return found.refused(&failure{kind: refused, err: fmt.Errorf("%w%s %s", err, fullStop(err), sinceTheQuestion(ctx, found)), fromServer: true})
	}
	if err != nil {
		return found.notChanged(ctx, err, "The control plane may have taken your decision, and the command does not send it again")
	}
	done := resultOf(question, answer)
	return printChange(options, d.asJSON, answer, found.fact(done.fact), func(out io.Writer) {
		fmt.Fprintf(out, "%s %s.\n", found.named(), done.text)
		printNewBudget(out, d.budget)
		printHowToFollow(out, found.id, found.flags)
	})
}

type decisionResult struct{ text, fact string }

func resultOf(question *decision.Question, answer proto.Message) decisionResult {
	job := question.Page.GetJob()
	switch question.Kind {
	case decision.Approve:
		return decisionResult{"is approved, and goes on after the gate", "is approved"}
	case decision.Deny:
		return decisionResult{"is denied, so it ended as cancelled", "is denied"}
	case decision.SendBack:
		return decisionResult{"is sent back to step " + termtext.OneLine(job.GetGate().GetSendBackTo()) + ", which reads your message", "is sent back"}
	case decision.Merge:
		merged, _ := answer.(*tsunev1.MergePullRequestResponse)
		number := job.GetPullRequest().GetNumber()
		if merged.GetJob().GetState() == tsunev1.JobState_JOB_STATE_DONE {
			return decisionResult{fmt.Sprintf("is done, because the forge merged pull request #%d", number), "is merged"}
		}
		return decisionResult{fmt.Sprintf("went to the forge. Pull request #%d is merged, or it waits in the merge queue", number), "went to the forge, and its pull request is merged or waits in the merge queue"}
	}
	return decisionResult{"runs again from step " + termtext.OneLine(job.GetHeldPush().GetStep()) + ", and may push the change that the push guard held", "runs again, and may push its change"}
}

func refusal(format string, args ...any) error {
	return &failure{kind: refused, err: fmt.Errorf(format, args...)}
}

func notAsked(found foundJob, kind decision.Kind, err error) error {
	toSee := "To see how it stands, use " + found.show()
	if other, ok := errors.AsType[*decision.NotAskedError](err); ok {
		found.page = other.Page
		if other.Reason != "" {
			reason := errors.New(termtext.OneLine(other.Reason))
			return found.refused(refusal("%w%s %s", reason, fullStop(reason), wayOut(found, kind, toSee)))
		}
		return found.refused(refusal("%s. The state of the job is %s. %s", doesNotAsk(kind, other.Page.GetJob()), stateWord(other.Page.GetJob().GetState()), toSee))
	}
	if unnamed, ok := errors.AsType[*decision.UnnamedError](err); ok {
		found.page = unnamed.Page
		return found.refused(refusal("%s", withoutName(found, kind)))
	}
	if _, ok := errors.AsType[*decision.MovedOnError](err); ok {
		return found.refused(refusal("the job moved on while the command read it, so nothing changed. %s", toSee))
	}
	if hidden, ok := errors.AsType[*decision.NotShownError](err); ok {
		reason := refused
		if known, ok := errors.AsType[*failure](err); ok {
			reason = known.kind
		}
		return found.refused(&failure{kind: reason, fromServer: true,
			err: fmt.Errorf("the command cannot show %s, so it does not ask: %w%s %s. If it still waits for you, decide in the web app: %s", hidden.What, hidden.Err, fullStop(hidden.Err), toSee, found.webPage())})
	}
	return err
}

func wayOut(found foundJob, kind decision.Kind, toSee string) string {
	if kind != decision.AllowPush {
		return toSee
	}
	from := found.page.GetRerunFrom()
	if from == "" {
		return "Run the job again from its first step, without its saved change. Use " + found.rerun("")
	}
	return "Run the job again from the step in its place, which keeps the change. A trigger step after it can start its jobs again. Use " + found.rerun(from)
}

func (f foundJob) rerun(from string) string {
	command := "tsune job rerun " + shellWord(f.id)
	if from != "" {
		command += " --from " + shellWord(termtext.OneLine(from))
	}
	return command + f.flags
}

func fullStop(after error) string {
	if strings.HasSuffix(after.Error(), ".") {
		return ""
	}
	return "."
}

func doesNotAsk(kind decision.Kind, job *tsunev1.Job) string {
	switch {
	case kind == decision.Merge && job.GetState() == tsunev1.JobState_JOB_STATE_FAILED && job.GetPullRequest() != nil:
		return "the job failed, so Tsune does not merge its pull request"
	case kind == decision.Merge:
		return "it has no pull request that waits for a person to merge it"
	case kind == decision.AllowPush:
		return "it has no push that the push guard held"
	case kind == decision.SendBack && decision.Approve.Fits(job):
		return "its gate names no step to send the job back to"
	}
	return "it does not wait at a gate"
}

func withoutName(found foundJob, kind decision.Kind) string {
	job := found.page.GetJob()
	switch kind {
	case decision.Merge:
		why := "the control plane does not say which commit the merge gate judged"
		if job.GetMergeGate() == nil {
			why = "no merge gate judged the pull request"
		}
		return why + ", so merge it on the forge: " + termtext.OneLine(job.GetPullRequest().GetUrl())
	case decision.AllowPush:
		return "Tsune held this push before an update, so nobody can allow it. Run the job again, and then read what the push guard finds: " +
			found.rerun(found.page.GetRerunFrom())
	}
	return "the gate names no run, so your answer could count for another gate. Decide in the web app: " + found.webPage()
}

func sinceTheQuestion(ctx context.Context, found foundJob) string {
	toSee := "To see how it stands, use " + found.show()
	response, err := found.client().GetJob(ctx, connect.NewRequest(&tsunev1.GetJobRequest{JobId: found.id}))
	if err != nil {
		return toSee
	}
	job := response.Msg.GetJob()
	now := "The state of the job is now " + stateWord(job.GetState()) + ". " + toSee
	read, gate := found.page.GetJob().GetGate(), job.GetGate()
	if read.GetRunId() == "" || gate.GetDecision() == tsunev1.GateDecision_GATE_DECISION_UNSPECIFIED {
		return now
	}
	// The server keeps no name of a decided gate, so this can be a later gate than the one of the question.
	return fmt.Sprintf("You read the gate %s. Since then, %s at %s. %s", termtext.OneLine(read.GetStep()), whoDecided(gate), jobwords.Time(gate.GetDecidedAt()), now)
}

func whoDecided(gate *tsunev1.Gate) string {
	who := termtext.OneLine(gate.GetDecidedBy())
	if who == "" {
		who = "somebody"
	}
	switch gate.GetDecision() {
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
