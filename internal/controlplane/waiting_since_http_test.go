package controlplane_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

func waitsSince(job *tsunev1.Job) *timestamppb.Timestamp {
	switch groupFor(job) {
	case needsPerson:
		if job.State == tsunev1.JobState_JOB_STATE_WAITING {
			return job.Gate.GetWaitingSince()
		}
		return job.PullRequest.GetStateChangedAt()
	case groupFailed:
		return job.UpdatedAt
	}
	return nil
}

func sameTime(one, other *timestamppb.Timestamp) bool {
	return (one == nil) == (other == nil) && one.AsTime().Equal(other.AsTime())
}

func TestAJobThatTheStreamNamesHasItsNewTime(t *testing.T) {
	clock := planetest.NewClock(time.Now())
	p := planetest.Start(t, planetest.Options{Clock: clock, Factory: planetest.Pipelines(gated())})
	runner := p.NewRunner(t, "runner-1")
	id := p.StartJob(t, planetest.NewJob("streamed")).Id
	run := runner.Next(t).RunID
	stream := watchBoard(t, p)
	named := func(when string, state tsunev1.JobState) *timestamppb.Timestamp {
		t.Helper()
		for {
			untilNamed(stream, id)
			job := p.Job(t, id).Job
			if job.State != state {
				continue
			}
			list := listed(t, p, &tsunev1.ListJobsRequest{})
			if len(list.Jobs) != 1 || !sameTime(list.Jobs[0].WaitingSince, job.WaitingSince) {
				t.Errorf("%s: the list says %v, and the page says %v", when, list.Jobs, job.WaitingSince)
			}
			if want := waitsSince(job); !sameTime(job.WaitingSince, want) {
				t.Errorf("%s: the job waits since %v, want %v", when, job.WaitingSince, want)
			}
			return job.WaitingSince
		}
	}
	runner.Complete(t, run, pausedAtTheSpec("Go?"))
	atGate := named("at the gate", tsunev1.JobState_JOB_STATE_WAITING)
	clock.Advance(time.Minute)
	planetest.Must(t, p.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: id})
	named("after the approval", tsunev1.JobState_JOB_STATE_QUEUED)
	clock.Advance(time.Minute)
	runner.Complete(t, runner.Next(t).RunID, runnerv1.Completion{State: string(runs.Failed), FailedStep: "implement", Error: "it broke"})
	if failed := named("after the failure", tsunev1.JobState_JOB_STATE_FAILED); !failed.AsTime().After(atGate.AsTime()) {
		t.Errorf("the job failed at %v and stopped at its gate at %v, want the failure later", failed, atGate)
	}
}
