package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobclient"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	timeoutFlag  = "timeout"
	mostOfAState = 500
)

var errTimeIsOver = errors.New("the time of --timeout is over")

func newJobWaitCommand(options *commandOptions) *cobra.Command {
	var server serverFlags
	var asJSON bool
	var timeout time.Duration
	command := &cobra.Command{
		Use:   "wait <job>",
		Short: "Wait until a job ends or needs a person",
		Long: "Wait while Tsune works on a job, and then say in one line how the job stands. The exit code says it too:\n\n" +
			"    0  the job is done\n" +
			"    8  the job needs a person, or this program does not know its state\n" +
			"    9  the job failed, or it is cancelled\n" +
			"  124  the time of --timeout is over\n\n" +
			"A job is also done when a person closed its pull request without a merge. If the next command needs the merge, first check the exit code, and then read .job.pullRequest.state in the JSON. " +
			"It is PULL_REQUEST_STATE_MERGED after a merge.\n\n" +
			"The command does not wait for the person. While the job still needs one, a second wait ends at once with 8.\n\n" +
			"Each change of the job is one line on stderr, but a change that is over within a second can be absent. If the connection is lost, the command says so and tries again, with no limit of its own. The first connection must work. " + jobNameHelp,
		Args: oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			if command.Flags().Changed(timeoutFlag) && timeout <= 0 {
				return wrongUse(fmt.Errorf("--%s must be longer than zero, such as 30m", timeoutFlag))
			}
			wait := &jobWait{options: options, server: server, id: termtext.OneLine(args[0]), pace: newReadPace()}
			page, err := wait.within(command.Context(), timeout)
			if err != nil {
				return err
			}
			if err := printAnswer(options.stdout, asJSON, page, func(out io.Writer) {
				fmt.Fprintf(out, "%s: %s\n", wait.id, lineOf(jobwords.OutcomeOf(page)))
			}); err != nil {
				return err
			}
			return codeOf(page.GetJob())
		},
	}
	command.Flags().DurationVar(&timeout, timeoutFlag, 0, "the longest `time` to wait, such as 30m or 2h, from the start of the command (default: no limit)")
	addJSONFlag(command, &asJSON)
	server.add(command, "API token that can read")
	return command
}

func works(job *tsunev1.Job) bool { return job.GetGroup() == tsunev1.JobGroup_JOB_GROUP_WORKING }

func codeOf(job *tsunev1.Job) error {
	state := job.GetState()
	switch job.GetGroup() {
	case tsunev1.JobGroup_JOB_GROUP_FAILED:
		return endedBadly
	case tsunev1.JobGroup_JOB_GROUP_ENDED:
		switch state {
		case tsunev1.JobState_JOB_STATE_DONE:
			return nil
		case tsunev1.JobState_JOB_STATE_FAILED, tsunev1.JobState_JOB_STATE_CANCELLED:
			return endedBadly
		}
	}
	return needsPerson
}

func lineOf(text string) string {
	line := []rune(termtext.OneLine(text))
	if len(line) <= mostOfAState {
		return string(line)
	}
	return string(line[:mostOfAState-1]) + "…"
}

type jobUpdate struct {
	jobclient.JobUpdate
	end error
}

type jobAnswer struct {
	page *tsunev1.GetJobResponse
	err  error
}

// jobWait belongs to the goroutine of follow, and the others only send to its channels.
type jobWait struct {
	options *commandOptions
	server  serverFlags
	id      string

	updates chan jobUpdate
	answers chan jobAnswer
	pace    *readPace
	// overtaken says that the job changed during the read, so the read can show a state that is over.
	overtaken bool
	lost      bool
	last      string
	noted     string
}

// within cancels with its own timer, because the server would get the deadline of a context and could answer first.
func (w *jobWait) within(ctx context.Context, timeout time.Duration) (*tsunev1.GetJobResponse, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if timeout > 0 {
		timer := time.AfterFunc(timeout, func() { cancel(errTimeIsOver) })
		defer timer.Stop()
	}
	release := context.AfterFunc(ctx, func() { endWritesAfter(w.options.stderr, time.Second) })
	defer release()
	page, err := w.follow(ctx)
	if err != nil && context.Cause(ctx) == errTimeIsOver {
		return nil, &failure{kind: timeIsOver, err: errors.New(w.after(timeout))}
	}
	return page, err
}

func (w *jobWait) after(timeout time.Duration) string {
	if w.last == "" {
		return fmt.Sprintf("the time is over after %s, and the control plane did not say how %s stands", shortTime(timeout), w.id)
	}
	said := fmt.Sprintf("the time is over after %s, and %s did not end. Its last state is: %s", shortTime(timeout), w.id, w.last)
	if w.lost {
		said += ". The connection is lost, so this state can be old"
	}
	return said
}

func shortTime(length time.Duration) string {
	text := length.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

func (w *jobWait) follow(ctx context.Context) (*tsunev1.GetJobResponse, error) {
	w.pace.starts()
	found, err := findJob(ctx, w.options, w.server, w.id)
	if err != nil {
		return nil, err
	}
	w.id = found.id
	w.pace.ends(true)
	defer w.pace.due.Stop()
	if w.shows(found.page) {
		return found.page, nil
	}
	w.updates, w.answers = make(chan jobUpdate), make(chan jobAnswer)
	go w.watch(ctx)
	for {
		var page *tsunev1.GetJobResponse
		var err error
		select {
		case <-ctx.Done():
		case update := <-w.updates:
			err = w.takes(ctx, update)
		case answer := <-w.answers:
			page, err = w.gets(answer)
		case <-w.pace.due.C:
			w.reads(ctx)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if page != nil || err != nil {
			return page, err
		}
	}
}

func (w *jobWait) watch(ctx context.Context) {
	watch := watchJob(ctx, w.options, w.server, revisionWithIDPrefix, w.id, nil)
	for {
		update, end := watch.Next()
		send(ctx, w.updates, jobUpdate{update, end})
		if end != nil {
			return
		}
	}
}

func (w *jobWait) reads(ctx context.Context) {
	w.pace.starts()
	w.overtaken = false
	go func() {
		found, err := findJob(ctx, w.options, w.server, w.id)
		send(ctx, w.answers, jobAnswer{found.page, err})
	}()
}

func (w *jobWait) takes(ctx context.Context, update jobUpdate) error {
	if update.end != nil {
		return w.explained(update.end)
	}
	w.overtaken = w.overtaken || update.ReadAgain || len(update.Events) > 0
	w.pace.hears(update.Connection, update.ReadAgain, len(update.Events)+len(update.Runs) > 0)
	if update.Connection.Why != nil {
		w.loses(update.Connection.Why)
	}
	// A proxy can stop each stream. The read comes after the try, because the try finds out if this is another database.
	if update.Connection.State == jobclient.Lost && !w.pace.reading && time.Since(w.pace.asked) >= regularRead {
		w.reads(ctx)
	}
	return nil
}

// explained is for the last seq of this watch, which only a server with another database refuses.
func (w *jobWait) explained(err error) error {
	known, ok := errors.AsType[*failure](err)
	if !ok || known.kind != usage || !known.fromServer {
		return err
	}
	return &failure{kind: failed, fromServer: true, err: fmt.Errorf("the control plane does not have the last change of %s that this command saw. It possibly uses another database now, such as an older copy: %w", w.id, err)}
}

func (w *jobWait) gets(answer jobAnswer) (*tsunev1.GetJobResponse, error) {
	w.pace.ends(answer.err == nil)
	if answer.err != nil {
		if endsWatch(answer.err, true) {
			return nil, answer.err
		}
		w.loses(answer.err)
		return nil, nil
	}
	if w.lost && w.pace.connected {
		w.lost = false
		w.says("connected again")
	}
	if w.shows(answer.page) && !w.overtaken {
		return answer.page, nil
	}
	return nil, nil
}

// shows says if Tsune does not go on with the job.
func (w *jobWait) shows(page *tsunev1.GetJobResponse) bool {
	if !works(page.GetJob()) {
		w.last = lineOf(jobwords.OutcomeOf(page))
		return true
	}
	w.last = lineOf(jobwords.NowIn(page))
	if w.last != w.noted {
		w.noted = w.last
		w.says(w.last)
	}
	return false
}

func (w *jobWait) loses(why error) {
	if !w.lost {
		w.lost = true
		w.says("lost the connection, so the command tries again: " + lineOf(why.Error()))
	}
}

func (w *jobWait) says(text string) {
	_, _ = fmt.Fprintf(w.options.stderr, "%s: %s\n", w.id, text)
}
