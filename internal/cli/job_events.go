package cli

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobclient"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

func newJobEventsCommand(options *commandOptions) *cobra.Command {
	var server serverFlags
	var asJSON, follows bool
	var after int64
	command := &cobra.Command{
		Use:   "events <job>",
		Short: "Print the events of a job as JSON lines",
		Long: "Print each change that Tsune recorded for a job, oldest first, as one JSON object on each line. The output is always JSON, and --json only makes an error JSON too.\n\n" +
			"With --follow, the command prints new events until the job needs a person, failed or ended, and then exits with 0. If the connection is lost, it tries again. No event is missing, and none comes twice. " +
			"To see how the job stands, use tsune job wait or tsune job show. " + jobNameHelp,
		Args: oneJob,
		RunE: func(command *cobra.Command, args []string) error {
			if after < 0 {
				return wrongUse(errors.New("--after must not be negative"))
			}
			log := &eventLog{options: options, server: server, id: termtext.OneLine(args[0]), after: after}
			if follows {
				return log.follow(command.Context())
			}
			client, err := log.find(command.Context())
			if err != nil {
				return err
			}
			return log.print(command.Context(), client)
		},
	}
	command.Flags().Int64Var(&after, "after", 0, "only the events after the one with this `seq`")
	command.Flags().BoolVar(&follows, "follow", false, "print new events until the job needs a person, failed or ended")
	addJSONFlag(command, &asJSON)
	server.add(command, "API token that can read")
	return command
}

type eventLog struct {
	options *commandOptions
	server  serverFlags
	id      string
	after   int64
	// known says that the server had the seq in after.
	known bool
}

func (l *eventLog) follow(ctx context.Context) error {
	err := follow(ctx, l.options, l.says, func(ctx context.Context) *jobclient.Watch[jobclient.JobUpdate] {
		return watchJob(ctx, l.options, l.server, revisionWithEvents, l.id, new(l.after))
	}, func(update jobclient.JobUpdate) heard {
		return heard{connection: update.Connection, readAgain: update.ReadAgain, changed: len(update.Events) > 0}
	}, l.readToEnd)
	if l.known {
		return anotherDatabase(l.id, err)
	}
	return err
}

// readToEnd reads the job before its events, so the events that led to its state are among the printed ones.
func (l *eventLog) readToEnd(ctx context.Context) (ended bool, err error) {
	client, err := l.find(ctx)
	if err != nil {
		return false, err
	}
	page, err := client.GetJob(ctx, connect.NewRequest(&tsunev1.GetJobRequest{JobId: l.id}))
	if err != nil {
		return false, err
	}
	return !works(page.Msg.Job), l.print(ctx, client)
}

func (l *eventLog) find(ctx context.Context) (tsunev1connect.JobServiceClient, error) {
	found, err := findJobID(ctx, l.options, l.server, l.id, revisionWithEvents)
	if err != nil {
		return nil, err
	}
	l.id = found.id
	return found.client(), nil
}

func (l *eventLog) print(ctx context.Context, client tsunev1connect.JobServiceClient) error {
	for {
		from := l.after
		response, err := client.ListJobEvents(ctx, connect.NewRequest(&tsunev1.ListJobEventsRequest{JobId: l.id, AfterSeq: l.after}))
		if err != nil {
			return err
		}
		l.known = true
		for _, event := range response.Msg.Events {
			if event.Seq <= l.after {
				continue
			}
			if err := printLine(l.options.stdout, event); err != nil {
				return err
			}
			l.after = event.Seq
		}
		if !response.Msg.HasMore || l.after == from {
			return nil
		}
	}
}

func (l *eventLog) says(text string) {
	_, _ = fmt.Fprintf(l.options.stderr, "%s: %s\n", l.id, text)
}
