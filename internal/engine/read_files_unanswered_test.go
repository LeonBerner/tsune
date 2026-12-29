package engine_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
)

const betweenTries = 30 * time.Second

var badGateway = forge.Classify(forge.Transient, errors.New("bad gateway"))

func isSilent(fake *forgetest.Forge, err error) {
	fake.OnRead = func(context.Context, forgetest.RepositoryRead) error { return err }
}

func clockStops(e *engine.Engine) time.Time {
	now := e.Store.Now().UTC().Truncate(time.Second)
	storeOf(e).SetClock(func() time.Time { return now })
	return now
}

// triesAgain is a look at a job that still waits for the forge after it.
func triesAgain(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	if next := looks(t, e, job); next != (engine.Next{Wait: betweenTries}) {
		t.Fatalf("the next look is %+v (%s), want it after %s", next, lastMessage(t, e, job.ID), betweenTries)
	}
	if got := reloaded(t, e, job); got.State != jobs.Working || got.RepositoryFiles != "" {
		t.Fatalf("the job is %s with the files %q, want it to wait", got.State, got.RepositoryFiles)
	}
	hasNoRun(t, e, job)
}

func waitsUntil(t *testing.T, e *engine.Engine, job record.Job, want time.Time) {
	t.Helper()
	wait, err := e.Wait(t.Context(), reloaded(t, e, job))
	if err != nil || wait.FailsAt != nil || !reflect.DeepEqual(wait.Reasons, []engine.WaitReason{engine.NoForgeAnswer{Repo: job.Repo, FailsAt: want}}) {
		t.Fatalf("the job waits, because %+v (%v), want the forge until %s", wait, err, want)
	}
}

func TestAJobRunsWithTheFilesThatTheForgeSendsAtTheThirdTry(t *testing.T) {
	because := func(what string) error {
		return fmt.Errorf("%s (token %s) at %s", what, tokenOfTheForge, urlWithALogin)
	}
	for name, err := range map[string]error{
		"a server error":    forge.Classify(forge.Transient, because("bad gateway")),
		"too many requests": forge.Classify(forge.RateLimited, because("API rate limit exceeded")),
		"a timeout":         forge.Classify(forge.Transient, fmt.Errorf("%w: %w", because("read"), context.DeadlineExceeded)),
		"a plain timeout":   context.DeadlineExceeded,
		"an unknown error":  because("unexpected end of JSON input"),
	} {
		for call, what := range map[int]string{1: "Access", 2: "the first Folder", 4: "the last Folder"} {
			t.Run(name+", of "+what, func(t *testing.T) {
				e, fake := forgeEngine(t, workPipeline)
				pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
				job := newJob(t, e, record.NewJob{})
				for range 2 {
					before := len(fake.RepositoryReads())
					failsOnCall(fake, call, err)
					triesAgain(t, e, job)
					if got := len(fake.RepositoryReads()) - before; got != call {
						t.Errorf("%d calls, want no call after the error of call %d", got, call)
					}
					later(e, betweenTries)
				}
				if got := messages(t, e, job.ID); len(got) != 0 {
					t.Errorf("the job says %q, want nothing in its conversation while it waits", got)
				}
				fake.OnRead = nil
				looks(t, e, job)
				requireWorkOf(t, startsAt(t, e, ""), "compile")
			})
		}
	}
}

func TestAJobFailsAfterTenMinutesWithNoAnswer(t *testing.T) {
	for reason, err := range map[string]error{
		"the forge did not answer":                                    fmt.Errorf("token %s: %w", tokenOfTheForge, context.DeadlineExceeded),
		"the forge did not answer or did not take the login of Tsune": fmt.Errorf("token %s at %s", tokenOfTheForge, urlWithALogin),
		"the forge got too many requests":                             forge.Classify(forge.RateLimited, errors.New("API rate limit exceeded")),
	} {
		t.Run(reason, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
			job := newJob(t, e, record.NewJob{})
			isSilent(fake, context.DeadlineExceeded)
			start := clockStops(e)
			for range 20 {
				triesAgain(t, e, job)
				waitsUntil(t, e, job, start.Add(10*time.Minute))
				later(e, betweenTries)
			}
			isSilent(fake, err)
			stopsSaying(t, e, job, "owner/repo", reason+".", "The first try was 10m ago.")
			leaksNothing(t, strings.Join(messages(t, e, job.ID), "\n"))

			fake.OnRead = nil
			signal(t, e, job, orchestrator.Rerun{By: "alice"})
			requireWorkOf(t, startsAt(t, e, ""), "compile")
		})
	}
}

func TestARestartDoesNotStartTheTenMinutesAgain(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e := freshEngine(t, db, personWith(workPipeline))
	isSilent(fakeForge(e), badGateway)
	job := newJob(t, e, record.NewJob{})
	start := clockStops(e)
	triesAgain(t, e, job)

	next := freshEngine(t, db, personWith(workPipeline))
	isSilent(fakeForge(next), badGateway)
	at := start.Add(9 * time.Minute)
	storeOf(next).SetClock(func() time.Time { return at })
	triesAgain(t, next, job)
	waitsUntil(t, next, job, start.Add(10*time.Minute))
	later(next, time.Minute)
	stopsSaying(t, next, job, "did not answer")
}

func TestANewTurnHasTenMinutesOfItsOwn(t *testing.T) {
	reply := orchestrator.Reply{By: "alice", Comments: []jobs.Comment{{Body: "Use the new steps."}}}
	for how, turn := range map[string]struct {
		cancels bool
		signal  orchestrator.Signal
	}{
		"run again after a cancel":  {true, orchestrator.Rerun{By: "alice"}},
		"replied to while it waits": {false, reply},
	} {
		t.Run(how, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			isSilent(fake, badGateway)
			job := newJob(t, e, record.NewJob{})
			triesAgain(t, e, job)
			later(e, 11*time.Minute)
			// The new turn begins during the try that would end the old one.
			during(fake, 1, badGateway, func() {
				if turn.cancels {
					cancelJob(t, e, job)
				}
				signal(t, e, job, turn.signal)
				later(e, time.Second)
			})
			if next := looks(t, e, job); next.Wait != time.Second || reloaded(t, e, job).UnansweredSince != nil {
				t.Fatalf("the next look is %+v, want the new turn as it began, and a look in a second", next)
			}
			isSilent(fake, badGateway)
			start := clockStops(e)
			triesAgain(t, e, job)
			waitsUntil(t, e, job, start.Add(10*time.Minute))
		})
	}
}

func TestARefusalAfterATryWithNoAnswerFailsTheJobAtOnce(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	isSilent(fake, badGateway)
	job := newJob(t, e, record.NewJob{})
	triesAgain(t, e, job)
	isSilent(fake, forge.Classify(forge.Permanent, errors.New("Resource not accessible by integration")))
	later(e, betweenTries)
	stopsSaying(t, e, job, "owner/repo", "access")
}

func TestAJobThatWaitsForTheForgeLeavesItsPlaceToAnother(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	capAt(e, 1)
	job := newJob(t, e, record.NewJob{})
	run := startsAt(t, e, "")
	other := newJob(t, e, record.NewJob{Title: "The other job"})
	queueRuns(t, e)
	signal(t, e, job, orchestrator.Reply{By: "alice", Comments: []jobs.Comment{{Body: "Add a test."}}})
	complete(t, e, run.RunID, succeed(runnerv1.OutcomeNoChange, "Did the work."))
	if waiting := assign(t, e); waiting != nil {
		t.Fatalf("run = %+v, want none before the other job has a place", waiting)
	}
	isSilent(fake, badGateway)
	next := looks(t, e, job)
	if run := assign(t, e); next.Wait != betweenTries || run == nil || run.JobID != other.ID {
		t.Errorf("the next look is %+v and the run is %+v, want a run of the other job", next, run)
	}
}
