package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobclient"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

func newWatchCommand(options *commandOptions) *cobra.Command {
	var server serverFlags
	var asJSON, once bool
	command := &cobra.Command{
		Use:   "watch",
		Short: "Print the jobs that need a person, failed or work, again after each change",
		Long: fmt.Sprintf("Print the jobs that need a person, those that failed and those that Tsune works on. Print them again after each change, at most once each second, until Ctrl+C. "+
			"The list has the newest %d jobs that failed. With --json, each list is one JSON object on a line of its own.\n\n"+
			"If the connection is lost, the command tries again. The first connection must work.", record.DefaultBoardDoneLimit),
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			board := &watchedBoard{options: options, server: server, asJSON: asJSON}
			if once {
				return board.read(command.Context())
			}
			return board.follow(command.Context())
		},
	}
	command.Flags().BoolVar(&once, "once", false, "print the jobs one time, and end")
	addJSONFlag(command, &asJSON)
	server.add(command, "API token that can read")
	return command
}

// watchedStates are the states of the jobs that did not end, and of those that failed.
var watchedStates = []tsunev1.JobState{
	tsunev1.JobState_JOB_STATE_QUEUED, tsunev1.JobState_JOB_STATE_RUNNING, tsunev1.JobState_JOB_STATE_WAITING,
	tsunev1.JobState_JOB_STATE_PR_READY, tsunev1.JobState_JOB_STATE_FAILED,
}

type watchedBoard struct {
	options *commandOptions
	server  serverFlags
	asJSON  bool
	printed string
}

func (b *watchedBoard) follow(ctx context.Context) error {
	return follow(ctx, b.options, b.says, func(ctx context.Context) *jobclient.Watch[jobclient.JobsUpdate] {
		return watchJobs(ctx, b.options, b.server, revisionWithGroups)
	}, func(update jobclient.JobsUpdate) heard {
		return heard{connection: update.Connection, readAgain: update.ReadAgain, changed: len(update.Changed) > 0}
	}, func(ctx context.Context) (bool, error) { return false, b.read(ctx) })
}

func (b *watchedBoard) read(ctx context.Context) error {
	plane, err := dialControlPlane(ctx, b.options, b.server, revisionWithGroups)
	if err != nil {
		return err
	}
	list, err := jobQuery{states: watchedStates}.board(ctx, newClient(plane, operatorCallTimeout, tsunev1connect.NewJobServiceClient))
	if err != nil {
		return err
	}
	sortByGroup(list.Jobs)
	text := ""
	if b.asJSON {
		if text, err = encodeJSON(apiMessage{list}, ""); err != nil {
			return &failure{kind: failed, err: err}
		}
	} else {
		text = boardText(list, terminalColumns(b.options.stdout, 0))
	}
	if text == b.printed {
		return nil
	}
	between := ""
	if b.printed != "" && !b.asJSON {
		between = "\n"
	}
	b.printed = text
	return writeAnswer(b.options.stdout, between+text)
}

// boardText starts with the size of each group, so it also says that no job is there.
func boardText(list *tsunev1.ListJobsResponse, terminal int) string {
	sizes := map[int]int{}
	for _, job := range list.Jobs {
		sizes[jobwords.PlaceOf(job.Group)]++
	}
	var groups []string
	for place, group := range jobwords.Groups() {
		if group == tsunev1.JobGroup_JOB_GROUP_ENDED {
			continue
		}
		size := fmt.Sprintf("%s: %d", groupWord(group), sizes[place])
		if group == tsunev1.JobGroup_JOB_GROUP_FAILED && list.HasMore {
			size += fmt.Sprintf(" of %d", list.GetDoneTotal())
		}
		groups = append(groups, size)
	}
	var text strings.Builder
	fmt.Fprintln(&text, strings.Join(groups, ", "))
	if len(list.Jobs) > 0 {
		printJobs(&text, list.Jobs, terminal)
	}
	return text.String()
}

func (b *watchedBoard) says(text string) {
	_, _ = fmt.Fprintf(b.options.stderr, "watch: %s\n", text)
}
