package jobs

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	eventsv1 "github.com/LeonBerner/tsune/api/events/v1"
	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runs"
)

const tooManyRequests = "Tsune could not read the files of owner/repo: the forge got too many requests"

func TestTheFirstReadWithNoAnswerStartsTheTries(t *testing.T) {
	job := Job{State: Working, Replied: true, ResumeFromStep: "test", ResumeCheckpointRun: "run_1", UpdatedAt: t0}
	next, effects, err := Decide(job, FilesUnanswered{Reason: tooManyRequests}, now)
	if err != nil {
		t.Fatal(err)
	}
	want := job
	want.UnansweredSince, want.UpdatedAt = at(now), now
	if !reflect.DeepEqual(next, want) {
		t.Errorf("job = %+v, want only the time of the first try: %+v", next, want)
	}
	failsAt := now.Add(10 * time.Minute)
	if got := next.FilesFailAt(); got == nil || !got.Equal(failsAt) {
		t.Errorf("the job fails at %v, want %v", got, failsAt)
	}
	logged := Append{Actor: Actor, Body: eventsv1.FilesUnanswered{Move: eventsv1.Move{From: "working", To: "working"}, Reason: tooManyRequests, FailsAt: &failsAt}}
	if !reflect.DeepEqual(effects, []Effect{logged}) {
		t.Errorf("effects = %v, want only %v", effects, logged)
	}
}

func TestAJobWaitsTenMinutesForTheFilesOfItsRepository(t *testing.T) {
	job, _ := decide(t, Job{State: Working, UpdatedAt: t0}, FilesUnanswered{Reason: "The forge did not answer"}, now)
	for _, after := range []time.Duration{30 * time.Second, 10*time.Minute - 1} {
		next, effects, err := Decide(job, FilesUnanswered{Reason: tooManyRequests}, now.Add(after))
		if !errors.Is(err, ErrNoChange) || effects != nil || !reflect.DeepEqual(next, job) {
			t.Errorf("after %s: job = %+v, effects = %v, err = %v, want no change", after, next, effects, err)
		}
	}
	for after, waited := range map[time.Duration]string{10 * time.Minute: "10m", 11*time.Minute + 20*time.Second: "11m20s", time.Hour + 2*time.Minute: "1h2m"} {
		next, effects, err := Decide(job, FilesUnanswered{Reason: tooManyRequests}, now.Add(after))
		if err != nil {
			t.Fatal(err)
		}
		if next.State != Failed || next.UnansweredSince != nil {
			t.Errorf("after %s the job is %s since %v, want it failed", after, next.State, next.UnansweredSince)
		}
		logged := Append{Actor: Actor, Body: eventsv1.FilesUnanswered{Move: eventsv1.Move{From: "working", To: "failed"}, Reason: tooManyRequests}}
		message := lastPost(effects)
		if !reflect.DeepEqual(effects[0], logged) || !strings.HasPrefix(message, tooManyRequests+". ") || !strings.Contains(message, "The first try was "+waited+" ago.") {
			t.Errorf("after %s the effects are %v, want the reason of the last try and %s", after, effects, waited)
		}
		if !reflect.DeepEqual(effects[len(effects)-2:], []Effect{Notify{NotifyFailed}, Tell{Milestone: MilestoneFailed, Text: message}}) {
			t.Errorf("after %s the effects are %v, want them to tell that the job failed", after, effects)
		}
	}
}

func TestWhatEndsTheTriesOfAJob(t *testing.T) {
	waits, _ := decide(t, Job{State: Working, UpdatedAt: t0}, FilesUnanswered{Reason: tooManyRequests}, now)
	replied := Reply{By: "ana", Comments: []Comment{{Body: "Also fix the docs."}}}
	for name, events := range map[string][]Event{
		"the files":           {FilesRead{Hash: repositoryFiles, Commit: "abc123"}},
		"a refusal":           {CannotRun{Reason: "The forge refused."}},
		"a cancel":            {Cancel{By: "ana"}},
		"a reply":             {replied},
		"a run again":         {Cancel{By: "ana"}, RunAgain{By: "ana", Touch: TouchRerun}},
		"a reply to its end":  {Cancel{By: "ana"}, replied},
		"the end of the wait": {FilesUnanswered{Reason: tooManyRequests}},
	} {
		job, later := waits, now.Add(time.Hour)
		for _, event := range events {
			job, _ = decide(t, job, event, later)
		}
		if job.UnansweredSince != nil || job.FilesFailAt() != nil {
			t.Errorf("after %s the job still waits since %v", name, job.UnansweredSince)
		}
		if job.State != Working || job.RepositoryFiles != "" {
			continue
		}
		if job, _ = decide(t, job, FilesUnanswered{Reason: tooManyRequests}, later); job.State != Working || !job.FilesFailAt().Equal(later.Add(10*time.Minute)) {
			t.Errorf("after %s the job is %s until %v, want 10 new minutes", name, job.State, job.FilesFailAt())
		}
	}
}

func TestOnlyAJobThatWaitsForItsFilesTakesAReadWithNoAnswer(t *testing.T) {
	for want, job := range map[error]Job{
		ErrNoChange:   {State: Working, RepositoryFiles: repositoryFiles},
		ErrNotWorking: {State: Cancelled},
	} {
		if next, _, err := Decide(job, FilesUnanswered{Reason: tooManyRequests}, now); !errors.Is(err, want) || next.UnansweredSince != nil {
			t.Errorf("a %s job with the files %q: err = %v, want %v", job.State, job.RepositoryFiles, err, want)
		}
	}
}

func TestAJobHoldsNoPlaceWhileTheForgeGivesNoAnswer(t *testing.T) {
	job := Job{State: Working, RepositoryFiles: repositoryFiles, UpdatedAt: t0}
	for _, step := range []struct {
		event Event
		holds bool
	}{
		{RunStarted{Run: "run_1"}, true},
		{Reply{By: "ana", Comments: []Comment{{Body: "Also fix the docs."}}}, true},
		{RunEnded{Run: "run_1", Status: runs.Succeeded, Ending: Ending{Report: &runnerv1.Report{Outcome: runnerv1.OutcomeNoChange, Summary: "Done."}}}, true},
		{FilesUnanswered{Reason: tooManyRequests}, false},
		{FilesRead{Hash: repositoryFiles, Commit: "abc123"}, false},
		{RunStarted{Run: "run_2"}, true},
	} {
		if job, _ = decide(t, job, step.event, now); job.State != Working || job.HoldsPlace != step.holds {
			t.Fatalf("after %q the job is %s and holds a place: %v, want %v", step.event, job.State, job.HoldsPlace, step.holds)
		}
	}
}
