package engine_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/engine/enginetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/factory/live/livetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	jobstore "github.com/LeonBerner/tsune/internal/jobs/store"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

const (
	bothGates = "checkout spec g1? build g2? deploy"
	newGate   = "checkout spec new? g1? build g2? deploy"

	newGateLeftOut = `The pipeline changed at step "new" since this job saved its change, and no approval of gate "new" covers that. Run the job again from step "new" to keep its change.`
)

type gateShape struct {
	steps    string
	sendBack map[string]string
	retries  int
	merge    bool
	work     []string
}

func gated(steps string) gateShape { return gateShape{steps: steps} }

func stepName(step string) string { return strings.TrimRight(step, "?!") }

func stepAt(steps []string, name string) int {
	return slices.IndexFunc(steps, func(step string) bool { return stepName(step) == name })
}

func (p gateShape) yaml() string {
	var b strings.Builder
	b.WriteString("description: With gates.\n")
	if p.retries > 0 {
		fmt.Fprintf(&b, "retry:\n  run_failed: { retries: %d, backoff: 0s }\n", p.retries)
	}
	if p.merge {
		b.WriteString("merge_gate_run: merge\n")
	}
	if len(p.work) > 0 {
		fmt.Fprintf(&b, "work: [%s]\n", strings.Join(p.work, ", "))
	}
	b.WriteString("steps:\n")
	for _, step := range strings.Fields(p.steps) {
		name := stepName(step)
		fmt.Fprintf(&b, "  - name: %s\n", name)
		switch {
		case slices.Contains(p.work, name):
			b.WriteString("    agent: worker\n")
		case strings.HasSuffix(step, "!"):
			b.WriteString("    trigger: other\n")
		case !strings.HasSuffix(step, "?"):
			fmt.Fprintf(&b, "    run: %s.sh\n", name)
		default:
			fmt.Fprintf(&b, "    gate:\n      message: Is %s fine?\n", name)
			if to := p.sendBack[name]; to != "" {
				fmt.Fprintf(&b, "      send_back_to: %s\n", to)
			}
		}
	}
	if p.merge {
		b.WriteString("  - name: merge\n    run: tsune merge\n")
	}
	return b.String()
}

func (p gateShape) load(t *testing.T) *factory.Factory {
	t.Helper()
	files := sourcesWith(p.yaml(), "rules")
	files["pipelines/other.yaml"] = "description: Other.\nsteps:\n  - name: go\n    run: go.sh\n"
	files["agents/worker.md"] = agentText("claude", "The work of the person.")
	return loadSources(t, files)
}

func changePipeline(t *testing.T, e *engine.Engine, now gateShape) {
	t.Helper()
	reload(e, now.load(t), time.Hour, "bot-one")
}

func removePipeline(t *testing.T, e *engine.Engine) {
	t.Helper()
	reload(e, loadSources(t, map[string]string{"pipelines/other.yaml": quickPipeline}), time.Hour, "bot-one")
}

func gatesOn(t *testing.T, db *database.DB, p gateShape) *engine.Engine {
	t.Helper()
	store := jobstore.New(db)
	e := enginetest.New(t, engine.Options{Store: store, Snapshots: factory.NewStore(db, store), Live: livetest.New(live.Settings{Factory: p.load(t), RunTimeout: time.Hour, Handle: "bot-one"})})
	e.NotifyWebhook = "https://hooks.example.test"
	return e
}

func jobWithGates(t *testing.T, p gateShape) (*engine.Engine, record.Job) {
	t.Helper()
	e := gatesOn(t, databasetest.OpenSQLite(t), p)
	return e, newJob(t, e, record.NewJob{})
}

func approve(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	signal(t, e, job, orchestrator.ApproveGate{By: "alice"})
}

func startsAt(t *testing.T, e *engine.Engine, step string) *runnerv1.RunRequest {
	t.Helper()
	later(e, time.Minute)
	run := assignRun(t, e)
	if run.ResumeFromStep != step {
		t.Fatalf("the run starts at %q, want %q", run.ResumeFromStep, step)
	}
	return run
}

func waitsAt(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest, gate string) {
	t.Helper()
	complete(t, e, run.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: gate, Checkpoint: &runnerv1.Checkpoint{FailedStep: gate, HeadSHA: "sha-" + run.RunID, BaseRef: "origin/main"}})
}

func failsAt(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest, step string, changes ...func(*runnerv1.Completion)) {
	t.Helper()
	failed := runnerv1.Completion{State: string(runs.Failed), FailedStep: step, Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "sha-" + run.RunID, BaseRef: "origin/main"}, Stages: []runnerv1.StageResult{{Name: step, Kind: "step", State: "failed"}}}
	for _, change := range changes {
		change(&failed)
	}
	complete(t, e, run.RunID, failed)
}

func usageLimit(e *engine.Engine, wait time.Duration) func(*runnerv1.Completion) {
	return func(c *runnerv1.Completion) {
		c.UsageLimit = &runnerv1.UsageLimit{ResetsAt: e.Store.Now().Add(wait), Source: runnerv1.LimitFromStep}
	}
}

func atBuild(t *testing.T, p gateShape) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
	t.Helper()
	e, job := jobWithGates(t, p)
	waitsAt(t, e, startsAt(t, e, ""), "g1")
	approve(t, e, job)
	return e, job, startsAt(t, e, "build")
}

func runCount(t *testing.T, e *engine.Engine, job record.Job) int {
	t.Helper()
	all, err := storeOf(e).RunsOf(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func savedChange(t *testing.T, e *engine.Engine, job record.Job) (string, *runnerv1.Checkpoint) {
	t.Helper()
	run, checkpoint, err := e.Store.LatestCheckpoint(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	return run, checkpoint
}

func stopsWith(t *testing.T, e *engine.Engine, job record.Job, text string) {
	t.Helper()
	queueRuns(t, e)
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q of %s, want none", run.ResumeFromStep, stepList(run))
	}
	if got := reloaded(t, e, job); got.State != jobs.Failed {
		t.Fatalf("the job is %s, want it failed", got.State)
	}
	if got := lastMessage(t, e, job.ID); got != text {
		t.Fatalf("the job says %q, want %q", got, text)
	}
}

func staysStopped(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	sent := slices.DeleteFunc(notices(t, e, job.ID), func(notice record.Notice) bool { return notice.State != jobs.Failed })
	if len(sent) != 1 {
		t.Errorf("notices of the stop = %+v, want one", sent)
	}
	before := runCount(t, e, job)
	later(e, 24*time.Hour)
	noRunQueued(t, e, "the job stopped")
	if after := runCount(t, e, job); after != before {
		t.Errorf("the job went from %d to %d runs, want no retry", before, after)
	}
}

func rerunRefusals(t *testing.T, e *engine.Engine, job record.Job, steps ...string) {
	t.Helper()
	before := reloaded(t, e, job)
	for _, step := range steps {
		if _, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: step}); !errors.As(err, new(*engine.RefusedError)) {
			t.Errorf("a rerun from %s = %v, want it refused", step, err)
		}
	}
	if after := reloaded(t, e, job); !reflect.DeepEqual(after, before) {
		t.Errorf("job = %+v, want it as before %+v", after, before)
	}
}

func answersOf(t *testing.T, e *engine.Engine, job record.Job) engine.Answers {
	t.Helper()
	answers, err := e.Answers(t.Context(), reloaded(t, e, job))
	if err != nil {
		t.Fatal(err)
	}
	return answers
}

func answersAre(t *testing.T, e *engine.Engine, job record.Job, want engine.Answers) {
	t.Helper()
	if got := answersOf(t, e, job); got.ApprovalRefused != want.ApprovalRefused || got.SendBackTo != want.SendBackTo || !slices.Equal(got.RerunSteps, want.RerunSteps) {
		t.Fatalf("answers = %+v, want %+v", got, want)
	}
}

func refusesWith(t *testing.T, err error, text string) {
	t.Helper()
	var refused *engine.RefusedError
	if !errors.As(err, &refused) || refused.Because != engine.StateForbids || err.Error() != text {
		t.Errorf("err = %v, want it refused with %q", err, text)
	}
}

func TestEachAutomaticWayStopsAtAGateThatNobodyApproved(t *testing.T) {
	old := gateShape{steps: bothGates, retries: 2}
	now := gateShape{steps: newGate, retries: 2}
	for name, test := range map[string]struct {
		stop  func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest)
		wait  time.Duration
		saved bool
	}{
		"a retry after a failure":     {func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { failsAt(t, e, run, "build") }, time.Minute, true},
		"a retry after a lost runner": {func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { loseRunner(t, e, run) }, time.Minute, false},
		"a retry after an ended lease": {func(t *testing.T, e *engine.Engine, _ *runnerv1.RunRequest) {
			later(e, time.Hour)
			expireLeases(t, e)
		}, time.Hour, false},
		"the end of a usage limit": {func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) {
			failsAt(t, e, run, "build", usageLimit(e, 2*time.Hour))
		}, 3 * time.Hour, true},
	} {
		for when, first := range map[string]bool{"while a run works": true, "while no run works": false} {
			t.Run(name+", "+when, func(t *testing.T) {
				e, job, run := atBuild(t, old)
				gateRun := reloaded(t, e, job).ResumeCheckpointRun
				if first {
					changePipeline(t, e, now)
				}
				test.stop(t, e, run)
				if !first {
					changePipeline(t, e, now)
				}
				later(e, test.wait)
				stopsWith(t, e, job, newGateLeftOut)
				staysStopped(t, e, job)
				want := gateRun
				if test.saved {
					want = run.RunID
				}
				if id, _ := savedChange(t, e, job); id != want {
					t.Errorf("the saved change is the one of run %s, want %s", id, want)
				}
				goesOnThroughBothGates(t, e, job, want)
			})
		}
	}
}

func goesOnThroughBothGates(t *testing.T, e *engine.Engine, job record.Job, saved string) {
	t.Helper()
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "new"})
	first := startsAt(t, e, "new")
	if first.Checkpoint == nil || first.Checkpoint.HeadSHA != "sha-"+saved {
		t.Fatalf("the run starts from %+v, want the change of run %s", first.Checkpoint, saved)
	}
	waitsAt(t, e, first, "new")
	approve(t, e, job)
	waitsAt(t, e, startsAt(t, e, "g1"), "g1")
	approve(t, e, job)
	startsAt(t, e, "build")
}

func TestARunGoesOnWhenThePipelineDidNotChange(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest){
		"a retry after a failure":     func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { failsAt(t, e, run, "build") },
		"a retry after a lost runner": func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { loseRunner(t, e, run) },
		"the end of a usage limit": func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) {
			failsAt(t, e, run, "build", usageLimit(e, time.Minute))
			later(e, time.Hour)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, run := atBuild(t, gateShape{steps: bothGates, retries: 2})
			stop(t, e, run)
			startsAt(t, e, "build")
		})
	}
}

func TestEachWayOfAPersonStopsAtAGateThatNobodyApproved(t *testing.T) {
	refusal := strings.Replace(newGateLeftOut, "The", "the", 1)
	for name, test := range map[string]struct {
		stop func(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest)
		ask  func(e *engine.Engine, job record.Job, run string) error
		text string
	}{
		"an approval": {
			func(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
				e, job := jobWithGates(t, gated(bothGates))
				run := startsAt(t, e, "")
				waitsAt(t, e, run, "g1")
				return e, job, run
			},
			func(e *engine.Engine, job record.Job, run string) error {
				_, err := personActions(e).Approve(t.Context(), job.ID, "alice", "", engine.GateAnswer{Run: run})
				return err
			},
			`the pipeline changed at step "new" since this job saved its change, and no approval of gate "new" covers that. Send back, with a message, keeps the change and goes on from step "new".`,
		},
		"a rerun from a step": {failedAtBuild, func(e *engine.Engine, job record.Job, _ string) error {
			_, err := personActions(e).Rerun(t.Context(), job.ID, "alice", "", record.Again{FromStep: "build"})
			return err
		}, refusal},
		"a held push": {
			func(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
				e, job, run := atBuild(t, gated(bothGates))
				failsAt(t, e, run, "build", func(c *runnerv1.Completion) { c.PushHeld = &runnerv1.PushHeld{Findings: []string{"changes go.mod"}} })
				return e, job, run
			},
			func(e *engine.Engine, job record.Job, run string) error {
				_, err := personActions(e).Rerun(t.Context(), job.ID, "alice", "", record.Again{FromStep: "build", AllowHeldPush: true, ReadRun: run})
				return err
			}, refusal,
		},
		"a raised budget": {
			func(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
				e, job, run := atBuild(t, gated(bothGates))
				failsAt(t, e, run, "build", func(c *runnerv1.Completion) {
					c.OverBudget = &runnerv1.OverBudget{Scope: runnerv1.ScopeStep, Unit: runnerv1.UnitTokens, Limit: 10, Spent: 20, Step: "build"}
				})
				return e, job, run
			},
			func(e *engine.Engine, job record.Job, _ string) error {
				_, err := personActions(e).Rerun(t.Context(), job.ID, "alice", "", record.Again{FromStep: "build", Budget: &runnerv1.Budget{Tokens: new(int64(5000))}})
				return err
			}, refusal,
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, job, run := test.stop(t)
			before := reloaded(t, e, job)
			changePipeline(t, e, gated(newGate))
			refusesWith(t, test.ask(e, job, run.RunID), test.text)
			if after := reloaded(t, e, job); !reflect.DeepEqual(after, before) {
				t.Errorf("job = %+v, want it as before %+v", after, before)
			}
			noRunQueued(t, e, "Tsune refused the person")
			changePipeline(t, e, gated(bothGates))
			if err := test.ask(e, job, run.RunID); err != nil {
				t.Errorf("with the pipeline of before = %v, want it to count", err)
			}
			startsAt(t, e, "build")
		})
	}
}

func failedAtBuild(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
	t.Helper()
	e, job, run := atBuild(t, gated(bothGates))
	failsAt(t, e, run, "build")
	return e, job, run
}

func TestAChangeBetweenTheApprovalAndTheRunStopsTheJob(t *testing.T) {
	approved := func(t *testing.T, steps string) (*engine.Engine, record.Job) {
		e, job := jobWithGates(t, gated(steps))
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		approve(t, e, job)
		return e, job
	}
	t.Run("a new gate counts", func(t *testing.T) {
		e, job := approved(t, bothGates)
		changePipeline(t, e, gated(newGate))
		stopsWith(t, e, job, newGateLeftOut)
		staysStopped(t, e, job)
	})
	t.Run("only the gates of now count", func(t *testing.T) {
		e, _ := approved(t, bothGates)
		changePipeline(t, e, gated(newGate))
		changePipeline(t, e, gated(bothGates))
		startsAt(t, e, "build")
	})
	t.Run("the gates of the start count, not those of the approval", func(t *testing.T) {
		const both = "checkout spec g1? new? build deploy"
		e, job := jobWithGates(t, gated(both))
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		changePipeline(t, e, gated("checkout spec g1? build deploy"))
		approve(t, e, job)
		changePipeline(t, e, gated(both))
		stopsWith(t, e, job, `Nobody approved gate "new" for this change. Run the job again from step "g1" to keep its change.`)
	})
	t.Run("a gate that moved before the step counts", func(t *testing.T) {
		e, job := jobWithGates(t, gated("checkout spec build g1? deploy"))
		failsAt(t, e, startsAt(t, e, ""), "spec")
		changePipeline(t, e, gated("checkout g1? spec build deploy"))
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "spec"})
		refusesWith(t, err, `the pipeline changed at step "g1" since this job saved its change, and no approval of gate "g1" covers that. Run the job again from step "g1" to keep its change.`)
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "g1"})
		startsAt(t, e, "g1")
	})
}

func TestALostRunnerIsNoApproval(t *testing.T) {
	e, job := jobWithGates(t, gated("checkout spec g1? build deploy"))
	waitsAt(t, e, startsAt(t, e, ""), "g1")
	changePipeline(t, e, gateShape{steps: "checkout build spec g1? deploy", sendBack: map[string]string{"g1": "build"}})
	signal(t, e, job, orchestrator.SendBackGate{By: "alice", Message: "Build it again."})
	loseRunner(t, e, startsAt(t, e, "build"))
	changePipeline(t, e, gated("checkout spec g1? build deploy"))
	later(e, time.Minute)
	stopsWith(t, e, job, `Nobody approved gate "g1" for this change. Run the job again from step "g1" to keep its change.`)
}

func TestAnApprovalCountsOnlyForItsOwnGate(t *testing.T) {
	e, job, run := atBuild(t, gated(bothGates))
	failsAt(t, e, run, "deploy", usageLimit(e, time.Minute), func(c *runnerv1.Completion) { c.Checkpoint.FailedStep = "g2" })
	later(e, time.Hour)
	stopsWith(t, e, job, `Nobody approved gate "g2" for this change.`+rerunKeeps("g2"))
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "g2"})
	waitsAt(t, e, startsAt(t, e, "g2"), "g2")
	approve(t, e, job)
	startsAt(t, e, "deploy")
}

func TestAJobGoesOnByItselfAfterAUsageLimitBeforeAndBehindAGate(t *testing.T) {
	e, job := jobWithGates(t, gated(bothGates))
	afterLimit := func(run *runnerv1.RunRequest, step string) *runnerv1.RunRequest {
		t.Helper()
		failsAt(t, e, run, step, usageLimit(e, time.Minute))
		later(e, time.Hour)
		return startsAt(t, e, step)
	}
	waitsAt(t, e, afterLimit(startsAt(t, e, ""), "spec"), "g1")
	approve(t, e, job)
	waitsAt(t, e, afterLimit(startsAt(t, e, "build"), "build"), "g2")
	approve(t, e, job)
	afterLimit(startsAt(t, e, "deploy"), "deploy")
}

func TestAnApprovalNeedsTheWorkThatThePersonSaw(t *testing.T) {
	const moved = "checkout spec draft g1? build g2? deploy"
	t.Run("an approval", func(t *testing.T) {
		e, job := jobWithGates(t, gated(bothGates))
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		changePipeline(t, e, gated(moved))
		_, err := e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
		refusesWith(t, err, `the pipeline changed at step "draft" since this job saved its change, and no approval of gate "g1" covers that. Send back, with a message, keeps the change and goes on from step "draft".`)
		signal(t, e, job, orchestrator.SendBackGate{By: "alice", Message: "Draft it first."})
		waitsAt(t, e, startsAt(t, e, "draft"), "g1")
		approve(t, e, job)
		startsAt(t, e, "build")
	})
	t.Run("a rerun", func(t *testing.T) {
		e, job, _ := failedAtBuild(t)
		changePipeline(t, e, gated(moved))
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "build"})
		refusesWith(t, err, `the pipeline changed at step "draft" since this job saved its change, and no approval of gate "g1" covers that. Run the job again from step "draft" to keep its change.`)
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "draft"})
		startsAt(t, e, "draft")
	})
	t.Run("each gate waits again after a send back", func(t *testing.T) {
		e, job, run := atBuild(t, gateShape{steps: bothGates, retries: 1, sendBack: map[string]string{"g2": "spec"}})
		waitsAt(t, e, run, "g2")
		signal(t, e, job, orchestrator.SendBackGate{By: "alice", Message: "Start over."})
		failsAt(t, e, startsAt(t, e, "spec"), "spec")
		waitsAt(t, e, startsAt(t, e, "spec"), "g1")
		approve(t, e, job)
		waitsAt(t, e, startsAt(t, e, "build"), "g2")
		approve(t, e, job)
		startsAt(t, e, "deploy")
	})
}
