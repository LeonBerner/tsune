package engine_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

var endsOfARead = map[string]error{
	"the read succeeds":   nil,
	"the forge refuses":   forge.Classify(forge.NotFound, errors.New("no such repository")),
	"the forge is silent": forge.Classify(forge.Transient, errors.New("bad gateway")),
}

// during does something else in the call with this number, which then ends in err. The first call is 1.
func during(fake *forgetest.Forge, call int, err error, does func()) {
	calls := 0
	fake.OnRead = func(context.Context, forgetest.RepositoryRead) error {
		if calls++; calls != call {
			return nil
		}
		fake.OnRead = nil
		does()
		return err
	}
}

func eachRead(t *testing.T, test func(t *testing.T, call int, err error)) {
	for name, err := range endsOfARead {
		for call := 1; call <= callsOfARead; call++ {
			t.Run(fmt.Sprintf("%s, call %d", name, call), func(t *testing.T) { test(t, call, err) })
		}
	}
}

func looks(t *testing.T, e *engine.Engine, job record.Job) engine.Next {
	t.Helper()
	next, err := e.Advance(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("the look gives %v, want it to end quietly", err)
	}
	return next
}

func cancelJob(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	later(e, time.Second)
	if _, err := e.Cancel(t.Context(), job.ID, "alice"); err != nil {
		t.Fatal(err)
	}
}

func TestACancelDuringTheReadStays(t *testing.T) {
	eachRead(t, func(t *testing.T, call int, err error) {
		e, fake := forgeEngine(t, workPipeline)
		pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
		job := newJob(t, e, record.NewJob{})
		var cancelled record.Job
		var said []string
		during(fake, call, err, func() {
			cancelJob(t, e, job)
			cancelled, said = reloaded(t, e, job), messages(t, e, job.ID)
			later(e, time.Second)
		})
		looks(t, e, job)
		if got := reloaded(t, e, job); got.State != jobs.Cancelled || !reflect.DeepEqual(got, cancelled) {
			t.Errorf("the job is %+v, want it as the cancel left it: %+v", got, cancelled)
		}
		if got := messages(t, e, job.ID); !reflect.DeepEqual(got, said) || len(readsLogged(t, e, job)) != 0 {
			t.Errorf("the job says %q after the reads %q, want only %q", got, readsLogged(t, e, job), said)
		}
		hasNoRun(t, e, job)
	})
}

func TestATurnThatBeginsDuringAReadGetsTheFilesOfItsOwnRead(t *testing.T) {
	reply := orchestrator.Reply{By: "alice", Comments: []jobs.Comment{{Body: "Use the new steps."}}}
	for how, turn := range map[string]struct {
		cancels bool
		signal  orchestrator.Signal
	}{
		"run again after a cancel":  {true, orchestrator.Rerun{By: "alice"}},
		"replied to after a cancel": {true, reply},
		"replied to at work":        {false, reply},
	} {
		t.Run(how, func(t *testing.T) {
			eachRead(t, func(t *testing.T, call int, err error) {
				e, fake := forgeEngine(t, workPipeline)
				pushes(fake, "owner/repo", firstCommit, filesNamed("old"))
				job := newJob(t, e, record.NewJob{})
				during(fake, call, err, func() {
					if turn.cancels {
						cancelJob(t, e, job)
					}
					later(e, time.Second)
					signal(t, e, job, turn.signal)
					later(e, time.Second)
					pushes(fake, "owner/repo", secondCommit, filesNamed("new"))
				})
				next := looks(t, e, job)
				got := reloaded(t, e, job)
				if got.State != jobs.Working {
					t.Fatalf("the read before the new turn made the job %s: %s", got.State, lastMessage(t, e, job.ID))
				}
				if got.RepositoryFiles == "" && (next.Ended || next.Wait > time.Second) {
					t.Errorf("the next look is %+v, want it in a second, because the job awaits its run", next)
				}
				requireWorkOf(t, startsAt(t, e, ""), "new")
				if got := keptFiles(t, e, job); !maps.Equal(got, filesNamed("new")) {
					t.Errorf("the job keeps %q, want the files of the new commit", got)
				}
			})
		})
	}
}

func TestATurnThatBeginsBeforeTheRunIsMadeIsLookedAtSoon(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	pushes(fake, "owner/repo", firstCommit, filesNamed("old"))
	job := newJob(t, e, record.NewJob{})
	store, watched, came := storeOf(e), watch(e), false
	watched.queues = func(string) error {
		if came {
			return nil
		}
		came = true
		at := store.Now().Add(time.Second)
		store.SetClock(func() time.Time { return at })
		if _, err := store.Cancel(t.Context(), job.ID, "alice"); err != nil {
			return err
		}
		_, err := store.Rerun(t.Context(), job.ID, "alice", "")
		pushes(fake, "owner/repo", secondCommit, filesNamed("new"))
		return err
	}
	next := looks(t, e, job)
	e.Store = store
	if !came || next.Ended || next.Wait > time.Second {
		t.Errorf("the next look is %+v, want it in a second, because the job awaits its run", next)
	}
	requireWorkOf(t, startsAt(t, e, ""), "new")
}

func TestTwoServersThatReadAtTheSameTimeUseOneSetOfFiles(t *testing.T) {
	for how, queues := range map[string]bool{"the other one queued the run": true, "the other one only kept its files": false} {
		t.Run(how, func(t *testing.T) {
			eachRead(t, func(t *testing.T, call int, err error) {
				db := databasetest.OpenSQLite(t)
				e, other := freshEngine(t, db, personWith(workPipeline)), freshEngine(t, db, personWith(workPipeline))
				pushes(fakeForge(e), "owner/repo", firstCommit, filesNamed("mine"))
				pushes(fakeForge(other), "owner/repo", secondCommit, filesNamed("theirs"))
				job := newJob(t, e, record.NewJob{})
				during(fakeForge(e), call, err, func() {
					if queues {
						looks(t, other, job)
						return
					}
					takeFiles(t, other, job, filesNamed("theirs"))
				})
				looks(t, e, job)
				if got := runCount(t, e, job); got != 1 {
					t.Fatalf("the job has %d runs, want 1: %s", got, lastMessage(t, e, job.ID))
				}
				if logged := readsLogged(t, e, job); len(logged) != 1 {
					t.Errorf("the log has the reads %q, want one", logged)
				}
				if got := reloaded(t, e, job); got.State != jobs.Working {
					t.Errorf("the job is %s: %s", got.State, lastMessage(t, e, job.ID))
				}
				requireWorkOf(t, startsAt(t, e, ""), "theirs")
			})
		})
	}
}

func TestNoCallWaitsForTheForge(t *testing.T) {
	inTheForge := func(reach func(*testing.T, *engine.Engine) record.Job) func(*testing.T, *engine.Engine) record.Job {
		return func(t *testing.T, e *engine.Engine) record.Job {
			fakeForge(e)
			return reach(t, e)
		}
	}
	for name, test := range map[string]struct {
		job    func(*testing.T, *engine.Engine) record.Job
		signal orchestrator.Signal
		reads  int
	}{
		"a start":     {nil, nil, callsOfARead},
		"a run again": {inTheForge(failedJob), orchestrator.Rerun{By: "alice"}, callsOfARead},
		"a reply":     {jobInReview, orchestrator.Reply{By: "alice", Comments: []jobs.Comment{{Body: "Add a test."}}}, callsOfARead},
		"an approval": {inTheForge(gatedJob), orchestrator.ApproveGate{By: "alice"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			db := newDurableDatabase(t)
			e, log := db.loggedEngine(t)
			d, fake := db.durable(t, e), fakeForge(e)
			var job record.Job
			before := 0
			if test.job == nil {
				job = startDurableJob(t, d, "default")
			} else {
				job = test.job(t, e)
				before = len(fake.RepositoryReads())
				if _, err := d.Signal(t.Context(), job.ID, test.signal); err != nil {
					t.Fatal(err)
				}
			}
			if reads := fake.RepositoryReads()[before:]; len(reads) != 0 {
				t.Errorf("the call read %+v from the forge", reads)
			}
			if _, queued := queuedRunOf(t, e, job.ID); queued != (test.reads == 0) {
				t.Errorf("the call queued a run = %v, want %v", queued, test.reads == 0)
			}
			isQuiet(t, log)

			lead(t, d)
			if run := claim(t, e); run.JobID != job.ID {
				t.Fatalf("run = %+v, want one of the job", run)
			}
			if reads := fake.RepositoryReads()[before:]; len(reads) != test.reads {
				t.Errorf("the workflow read %+v, want %d calls", reads, test.reads)
			}
		})
	}
}

func TestAWorkflowReadsAgainAfterAStopOfItsServer(t *testing.T) {
	db := newDurableDatabase(t)
	e := db.engine(t)
	fake, reading := fakeForge(e), make(chan struct{}, 1)
	fake.OnRead = func(ctx context.Context, _ forgetest.RepositoryRead) error {
		select {
		case reading <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}
	d := db.durable(t, e)
	job := startDurableJob(t, d, "default")
	stop := lead(t, d)
	for len(reading) == 0 {
		if _, queued := queuedRunOf(t, e, job.ID); queued {
			t.Fatal("the job has a run, but nobody read the files of its repository")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	if got := reloaded(t, e, job); got.State != jobs.Working || got.RepositoryFiles != "" || !got.UpdatedAt.Equal(job.UpdatedAt) {
		t.Fatalf("the job is %+v (%s), want it as it was", got, lastMessage(t, e, job.ID))
	}
	hasRuns(t, e, job.ID)

	next := db.engine(t)
	fakeForge(next)
	lead(t, db.durable(t, next))
	if run := claim(t, next); run.JobID != job.ID {
		t.Fatalf("run = %+v, want one of the job", run)
	}
	hasRuns(t, next, job.ID, runs.Running)
}
