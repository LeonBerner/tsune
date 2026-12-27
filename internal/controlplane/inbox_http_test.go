package controlplane_test

import (
	"slices"
	"testing"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/jobs"
)

func inboxOf(t *testing.T, by *planetest.Client, request *tsunev1.ListJobsRequest) (*tsunev1.ListJobsResponse, []string) {
	t.Helper()
	request.View = tsunev1.JobListView_JOB_LIST_VIEW_INBOX
	list := planetest.Must(t, by.Jobs.ListJobs, request)
	ids := make([]string, 0, len(list.Jobs))
	for _, job := range list.Jobs {
		ids = append(ids, job.Id)
	}
	return list, ids
}

func TestAFailureIsInTheInboxForSevenDays(t *testing.T) {
	clock := planetest.NewClock(time.Now())
	p := planetest.Start(t, planetest.Options{Clock: clock})
	job := p.StartJob(t, planetest.NewJob("breaks"))
	runner := p.NewRunner(t, "runner-1")
	runner.Complete(t, runner.Next(t).RunID, broken)
	p.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_FAILED)
	for _, step := range []struct {
		after time.Duration
		want  []string
	}{{0, []string{job.Id}}, {jobs.FailedInInbox, []string{job.Id}}, {time.Second, nil}} {
		clock.Advance(step.after)
		if list, ids := inboxOf(t, p.Operator, &tsunev1.ListJobsRequest{}); !slices.Equal(ids, step.want) || int(list.Total) != len(step.want) || list.Counts.Failed != 1 {
			t.Errorf("%s later the inbox has %v, total=%d, failed=%d, want %v and the failure in the counts", step.after, ids, list.Total, list.Counts.Failed, step.want)
		}
	}
	if all := listed(t, p, &tsunev1.ListJobsRequest{}); all.Total != 1 {
		t.Errorf("the list has %d jobs, want the old failure to stay in it", all.Total)
	}
}

func TestTheInboxHasOnlyTheJobsAPersonMayRead(t *testing.T) {
	p := newTwoReposWith(t, planetest.Pipelines(gated()))
	runner := p.NewRunner(t, "runner-1")
	for range 2 {
		run := runner.Next(t)
		runner.Complete(t, run.RunID, pausedAtTheSpec("Go?"))
		p.WaitForState(t, run.JobID, tsunev1.JobState_JOB_STATE_WAITING)
	}
	for _, repository := range []string{planetest.Repository, secretRepo} {
		queued := planetest.NewJob("queued in " + repository)
		queued.Repository = repository
		p.StartJob(t, queued)
	}
	for name, test := range map[string]struct {
		by         *planetest.Client
		repository string
		want       []string
	}{
		"the operator":                       {p.Operator, "", []string{p.open.Id, p.secret.Id}},
		"the operator in one repository":     {p.Operator, secretRepo, []string{p.secret.Id}},
		"the member":                         {p.dev, "", []string{p.open.Id}},
		"the member in the other repository": {p.dev, secretRepo, nil},
	} {
		t.Run(name, func(t *testing.T) {
			list, ids := inboxOf(t, test.by, &tsunev1.ListJobsRequest{Repository: test.repository})
			slices.Sort(ids)
			slices.Sort(test.want)
			if !slices.Equal(ids, test.want) || int(list.Total) != len(test.want) || int(list.Counts.NeedsPerson) != len(test.want) {
				t.Errorf("the inbox has %v, total=%d, needs_person=%d, want %v", ids, list.Total, list.Counts.NeedsPerson, test.want)
			}
		})
	}
}
