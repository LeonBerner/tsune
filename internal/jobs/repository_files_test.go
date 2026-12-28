package jobs

import (
	"errors"
	"reflect"
	"testing"
	"time"

	eventsv1 "github.com/LeonBerner/tsune/api/events/v1"
	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runs"
)

const repositoryFiles = "hash-1"

func TestWhenAJobReadsTheFilesOfItsRepositoryAgain(t *testing.T) {
	inReview := Job{State: PRReady, PRNumber: 7, PRState: PROpen, PRStateAt: at(t0), Shipping: "watch-1", UpdatedAt: t0}
	atGate := Job{State: Waiting, Gate: &Gate{Run: "run_1", Step: "approve", WaitingSince: at(t0)}, UpdatedAt: t0}
	working := Job{State: Working, UpdatedAt: t0}
	failed := Job{State: Failed, UpdatedAt: t0}

	started, replied := RunStarted{Run: "run_2"}, reply("Use the helper.")
	approved := GateApproved{By: "ana", NextStep: "implement", CheckpointRun: "run_1"}
	forMergeGate := with(succeeded(runnerv1.OutcomePRReady, "Opened a fix."), func(e *RunEnded) { e.PR, e.MergeGateHead = openPR, "abc123" })
	commented := func(batch CommentBatch) PRComments {
		batch.Through = now
		return PRComments{Listed: inReview.Generation(), CommentBatch: batch}
	}
	twice := RetryPolicy{Retries: 2}

	const readAgain, kept = "", repositoryFiles
	for _, c := range []struct {
		name   string
		job    Job
		events []Event
		want   string
	}{
		{"run again from the first step", failed, []Event{RunAgain{By: "ana", Touch: TouchRerun}}, readAgain},
		{"a reply to a job that ended", failed, []Event{replied}, readAgain},
		{"a person's /tsune fix", inReview, []Event{commented(CommentBatch{Act: PRFix, By: "ana"})}, readAgain},
		{"a person's /tsune retry", inReview, []Event{commented(CommentBatch{Act: PRRetry, By: "ana"})}, readAgain},
		{"a reply during the last run", working, []Event{started, replied, succeeded(runnerv1.OutcomeNoChange, "Nothing to do.")}, readAgain},
		{"a reply during a run that only the merge gate run follows", working, []Event{started, replied, forMergeGate}, readAgain},

		{"a reply at a gate", atGate, []Event{replied, approved, started}, kept},
		{"a reply during a run that a later run follows", working, []Event{started, replied, RunEnded{Run: "run_2", Status: runs.Failed, Ending: Ending{Retry: policies}}, started}, kept},
		{"run again from a later step", failed, []Event{RunAgain{By: "ana", Touch: TouchRerun, FromStep: "test", CheckpointRun: "run_1"}}, kept},
		{"a retry", working, []Event{started, RunEnded{Run: "run_2", Status: runs.Failed, Ending: Ending{Retry: policies}}}, kept},
		{"an approval", atGate, []Event{approved}, kept},
		{"a send back", atGate, []Event{GateSentBack{By: "ana", Message: "Use the helper.", ToStep: "implement", CheckpointRun: "run_1"}}, kept},
		{"the merge gate run", working, []Event{started, forMergeGate, started}, kept},
		{"PR Steward's fix of a check", inReview, []Event{StewardRequeue{Listed: inReview.Generation(), Retry: twice, Prompt: "Fix the failing check."}}, kept},
		{"PR Steward's fix for a bot", inReview, []Event{commented(CommentBatch{Act: PRFix, By: "lint[bot]", Bot: true, Retry: twice})}, kept},
		{"an eval job that a person runs again from its first step", Job{State: Failed, Eval: true, UpdatedAt: t0}, []Event{RunAgain{By: "ana", Touch: TouchRerun}}, kept},
	} {
		t.Run(c.name, func(t *testing.T) {
			job := c.job
			job.RepositoryFiles = repositoryFiles
			for _, event := range c.events {
				job, _ = decide(t, job, event, now)
			}
			if job.State != Working {
				t.Fatalf("the job is %s, want it to go on to a run", job.State)
			}
			if job.RepositoryFiles != c.want {
				t.Errorf("the next run has the files %q, want %q", job.RepositoryFiles, c.want)
			}
		})
	}
}

func TestNothingElseChangesTheRepositoryFilesOfAJob(t *testing.T) {
	startsOver := func(job Job, event Event, next Job) bool {
		switch e := event.(type) {
		case RunAgain:
			return e.FromStep == ""
		case Reply:
			return !job.State.InTurn()
		case PRComments:
			return !e.Bot && e.Act != PRStop
		case RunEnded:
			return job.Replied && !next.Replied
		}
		return false
	}
	for _, in := range jobIn {
		for _, e := range events {
			job := in.job
			job.RepositoryFiles = repositoryFiles
			event := e.event(job)
			next, _, err := Decide(job, event, now)
			want := repositoryFiles
			if err == nil && startsOver(job, event, next) {
				want = ""
			}
			if next.RepositoryFiles != want {
				t.Errorf("%s | %s: the job has the files %q, want %q", in.name, e.name, next.RepositoryFiles, want)
			}
		}
	}
}

func TestAJobTakesTheFilesOfItsRepositoryOnlyWhenItHasNone(t *testing.T) {
	read := FilesRead{Hash: repositoryFiles, Commit: "abc123"}
	job := Job{State: Working, Replied: true, ResumeFromStep: "test", ResumeCheckpointRun: "run_1", HoldsPlace: true, RetryAt: at(now.Add(time.Hour)), UpdatedAt: t0}
	next, effects, err := Decide(job, read, now)
	if err != nil {
		t.Fatalf("a working job with no files refused them: %v", err)
	}
	want := job
	want.RepositoryFiles, want.UpdatedAt = repositoryFiles, now
	if !reflect.DeepEqual(next, want) {
		t.Errorf("job = %+v, want only its files changed: %+v", next, want)
	}
	logged := Append{Actor: Actor, Body: eventsv1.FilesRead{Move: eventsv1.Move{From: "working", To: "working"}, Hash: repositoryFiles, Commit: "abc123"}}
	if !reflect.DeepEqual(effects, []Effect{logged}) {
		t.Errorf("effects = %v, want only %v", effects, logged)
	}

	for name, c := range map[string]struct {
		job  Job
		read FilesRead
		want error
	}{
		"a job that has files": {Job{State: Working, RepositoryFiles: "hash-0"}, read, ErrNoChange},
		"a job that ended":     {Job{State: Cancelled}, read, ErrNotWorking},
		"files with no hash":   {Job{State: Working}, FilesRead{Commit: "abc123"}, ErrNoChange},
	} {
		if next, _, err := Decide(c.job, c.read, now); !errors.Is(err, c.want) || next.RepositoryFiles != c.job.RepositoryFiles {
			t.Errorf("%s: files = %q, err = %v, want %q and %v", name, next.RepositoryFiles, err, c.job.RepositoryFiles, c.want)
		}
	}
}
