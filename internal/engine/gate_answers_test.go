package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/engine/enginetest"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/factory/live/livetest"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

const putBack = " Put the pipeline back to keep the change, or cancel the job and run it again without it."

func sendBackKeeps(step string) string {
	return ` Send back, with a message, keeps the change and goes on from step "` + step + `".`
}

func rerunKeeps(step string) string {
	return ` Run the job again from step "` + step + `" to keep its change.`
}

func changedAt(step, gate string) string {
	return `The pipeline changed at step "` + step + `" since this job saved its change, and no approval of gate "` + gate + `" covers that.`
}

func small(text string) string {
	first := min(1, len(text))
	return strings.ToLower(text[:first]) + text[first:]
}

func waitingAt(t *testing.T, p gateShape, gate string) (*engine.Engine, record.Job) {
	t.Helper()
	return waitingOn(t, databasetest.OpenSQLite(t), p, gate)
}

func waitingOn(t *testing.T, db *database.DB, p gateShape, gate string) (*engine.Engine, record.Job) {
	t.Helper()
	e := gatesOn(t, db, p)
	job := newJob(t, e, record.NewJob{})
	run := startsAt(t, e, "")
	for _, step := range run.Steps {
		if step.Gate == nil {
			continue
		}
		waitsAt(t, e, run, step.Name)
		if step.Name == gate {
			break
		}
		approve(t, e, job)
		run = startsAt(t, e, run.Steps[stepOf(run, step.Name)+1].Name)
	}
	return e, job
}

func stepOf(run *runnerv1.RunRequest, name string) int {
	return slices.IndexFunc(run.Steps, func(step runnerv1.Step) bool { return step.Name == name })
}

func approvalRefusedWith(t *testing.T, e *engine.Engine, job record.Job, text string) {
	t.Helper()
	_, err := personActions(e).Approve(t.Context(), job.ID, "alice", "", engine.GateAnswer{})
	refusesWith(t, err, small(text))
	if got := reloaded(t, e, job); got.State != jobs.Waiting {
		t.Fatalf("the job is %s, want it to wait", got.State)
	}
}

func sendBack(t *testing.T, e *engine.Engine, job record.Job) error {
	t.Helper()
	actions := personActions(e)
	actions.Jobs, actions.Judge = storeOf(e), e
	_, err := actions.SendBack(t.Context(), job.ID, "alice", "", engine.SendBack{Message: "Look again."})
	return err
}

func TestAWaitingJobSaysWhatItTakesFromAPerson(t *testing.T) {
	back := map[string]string{"g1": "spec", "g2": "build"}
	for name, test := range map[string]struct {
		old, now gateShape
		gate     string
		want     engine.Answers
	}{
		"no change":                   {gated(bothGates), gated(bothGates), "g1", engine.Answers{}},
		"no change, with a step back": {gateShape{steps: bothGates, sendBack: back}, gateShape{steps: bothGates, sendBack: back}, "g2", engine.Answers{SendBackTo: "build"}},
		"the gate has a new name":     {gated(bothGates), gated("checkout spec g1b? build g2? deploy"), "g1", engine.Answers{ApprovalRefused: `Gate step "g1" is no longer in the pipeline.` + sendBackKeeps("g1b"), SendBackTo: "g1b"}},
		"the gate is gone":            {gated(bothGates), gated("checkout spec build g2? deploy"), "g1", engine.Answers{ApprovalRefused: `Gate step "g1" is no longer in the pipeline.` + sendBackKeeps("build"), SendBackTo: "build"}},
		"the gate is a plain step":    {gated(bothGates), gated("checkout spec g1 build g2? deploy"), "g1", engine.Answers{ApprovalRefused: `Step "g1" is no longer a gate.` + sendBackKeeps("g1"), SendBackTo: "g1"}},
		"a new gate, with a step back": {gateShape{steps: bothGates, sendBack: back}, gateShape{steps: newGate, sendBack: back}, "g1",
			engine.Answers{ApprovalRefused: changedAt("new", "new") + sendBackKeeps("spec"), SendBackTo: "spec"}},
		"a new gate before the step back": {gateShape{steps: bothGates, sendBack: back}, gateShape{steps: newGate, sendBack: back}, "g2",
			engine.Answers{ApprovalRefused: changedAt("new", "new") + sendBackKeeps("new"), SendBackTo: "new"}},
		"a trigger step ran in between":  {gated("checkout spec start! g1? build deploy"), gated("checkout spec new? start! g1? build deploy"), "g1", engine.Answers{ApprovalRefused: changedAt("new", "new") + putBack}},
		"a trigger step ran before":      {gated("checkout start! spec g1? build deploy"), gated("checkout start! spec new? g1? build deploy"), "g1", engine.Answers{ApprovalRefused: changedAt("new", "new") + sendBackKeeps("new"), SendBackTo: "new"}},
		"the pipeline has only checkout": {gated(bothGates), gated("checkout"), "g1", engine.Answers{ApprovalRefused: `Gate step "g1" is no longer in the pipeline.` + putBack}},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := waitingAt(t, test.old, test.gate)
			saved, _ := savedChange(t, e, job)
			changePipeline(t, e, test.now)
			answersAre(t, e, job, test.want)
			switch {
			case test.want.SendBackTo != "":
				if test.want.ApprovalRefused != "" {
					approvalRefusedWith(t, e, job, test.want.ApprovalRefused)
				}
				if err := sendBack(t, e, job); err != nil {
					t.Fatal(err)
				}
				if run := startsAt(t, e, test.want.SendBackTo); run.Checkpoint == nil || run.Checkpoint.HeadSHA != "sha-"+saved {
					t.Errorf("the run starts from %+v, want the change of run %s", run.Checkpoint, saved)
				}
			case test.want.ApprovalRefused != "":
				approvalRefusedWith(t, e, job, test.want.ApprovalRefused)
				refusesWith(t, sendBack(t, e, job), small(test.want.ApprovalRefused))
				_, err := e.Signal(t.Context(), job.ID, orchestrator.SendBackGate{By: "alice", Message: "Look again."})
				refusesWith(t, err, small(test.want.ApprovalRefused))
			default:
				if err := sendBack(t, e, job); err == nil {
					t.Error("the job goes back, but its gate names no step")
				}
				approve(t, e, job)
				startsAt(t, e, "build")
			}
		})
	}
}

func TestAnApprovalGoesOnAtAGateThatCameRightAfterIt(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	changePipeline(t, e, gated("checkout spec g1? new? build g2? deploy"))
	answersAre(t, e, job, engine.Answers{})
	approve(t, e, job)
	waitsAt(t, e, startsAt(t, e, "new"), "new")
	approve(t, e, job)
	startsAt(t, e, "build")
}

func TestAWaitingJobWithNoPipelineTakesNoApproval(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	removePipeline(t, e)
	answers := answersOf(t, e, job)
	if !strings.HasSuffix(answers.ApprovalRefused, putBack) || answers.SendBackTo != "" {
		t.Fatalf("answers = %+v, want a refusal that asks for the pipeline", answers)
	}
	approvalRefusedWith(t, e, job, answers.ApprovalRefused)
	if err := sendBack(t, e, job); err == nil {
		t.Error("the job goes back to a step of no pipeline")
	}
	changePipeline(t, e, gated(bothGates))
	approve(t, e, job)
	startsAt(t, e, "build")
}

func TestAWaitingJobThatSavedNothingTakesNoApproval(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e, job := waitingOn(t, db, gated(bothGates), "g1")
	if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM run_checkpoints`); err != nil {
		t.Fatal(err)
	}
	answersAre(t, e, job, engine.Answers{ApprovalRefused: strings.ToUpper(jobs.ErrNoGateChange.Error()[:1]) + jobs.ErrNoGateChange.Error()[1:]})
	approvalRefusedWith(t, e, job, jobs.ErrNoGateChange.Error())
	actions := personActions(e)
	actions.Jobs, actions.Judge = storeOf(e), e
	if _, err := actions.GateTriggers(t.Context(), reloaded(t, e, job)); err != nil {
		t.Errorf("the page of the job fails: %v", err)
	}
}

func TestARenamedGateAfterTheApprovalStopsTheJob(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	approve(t, e, job)
	changePipeline(t, e, gated("checkout spec g1b? build g2? deploy"))
	stopsWith(t, e, job, changedAt("g1b", "g1b")+rerunKeeps("g1b"))
	answersAre(t, e, job, engine.Answers{RerunSteps: []string{"spec", "g1b"}})
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "g1b"})
	waitsAt(t, e, startsAt(t, e, "g1b"), "g1b")
}

func TestAFailedJobNamesTheStepsThatItCanRunAgainFrom(t *testing.T) {
	const noStep = " Run the job again from its first step, without its saved change."
	for name, test := range map[string]struct {
		now     string
		from    string
		steps   []string
		stopped string
	}{
		"no change":                  {bothGates, "build", []string{"spec", "g1", "build"}, ""},
		"a new gate":                 {newGate, "new", []string{"spec", "new"}, changedAt("new", "new") + rerunKeeps("new")},
		"a new plain step":           {"checkout spec g1? extra build g2? deploy", "build", []string{"spec", "g1", "extra", "build"}, ""},
		"the step has a new name":    {"checkout spec g1? compile g2? deploy", "compile", []string{"spec", "g1", "compile"}, `Step "build" is no longer in the pipeline.` + rerunKeeps("compile")},
		"a new step before checkout": {"setup checkout spec g1? build g2? deploy", "g1", []string{"spec", "g1"}, changedAt("setup", "g1") + rerunKeeps("spec")},
		"all later steps are gone":   {"checkout spec", "spec", []string{"spec"}, `Step "build" is no longer in the pipeline.` + rerunKeeps("spec")},
		"only checkout is left":      {"checkout", "", nil, `Step "build" is no longer in the pipeline.` + noStep},
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("a retry", func(t *testing.T) {
				e, job, run := atBuild(t, gateShape{steps: bothGates, retries: 1})
				failsAt(t, e, run, "build")
				changePipeline(t, e, gateShape{steps: test.now, retries: 1})
				if test.stopped == "" {
					startsAt(t, e, "build")
					return
				}
				stopsWith(t, e, job, test.stopped)
				answersAre(t, e, job, engine.Answers{RerunSteps: test.steps})
			})
			t.Run("a person", func(t *testing.T) {
				e, job, _ := failedAtBuild(t)
				changePipeline(t, e, gated(test.now))
				answersAre(t, e, job, engine.Answers{RerunSteps: test.steps})
				var others []string
				for _, step := range strings.Fields(test.now) {
					if !slices.Contains(test.steps, stepName(step)) {
						others = append(others, stepName(step))
					}
				}
				rerunRefusals(t, e, job, append(others, "unknown")...)
				if test.from != "" {
					signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: test.from})
					startsAt(t, e, test.from)
				}
			})
		})
	}
}

func TestAFailedJobWithNoCheckoutAfterItsStepCanStillRunFromTheFirst(t *testing.T) {
	e, job, _ := failedAtBuild(t)
	changePipeline(t, e, gated("spec build checkout deploy"))
	answersAre(t, e, job, engine.Answers{})
	rerunRefusals(t, e, job, "spec", "build", "checkout", "deploy")
	signal(t, e, job, orchestrator.Rerun{By: "alice"})
	startsAt(t, e, "")
}

func TestARerunPastAStepThatIsGoneNamesTheStepThatKeepsTheChange(t *testing.T) {
	e, job, _ := failedAtBuild(t)
	changePipeline(t, e, gated("checkout spec g1? compile g2? deploy"))
	_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "g2"})
	if want := `the work stopped at step "build", which is no longer in the pipeline.` + rerunKeeps("compile"); err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestATextNamesTheTriggerStepThatStartsItsJobsAgain(t *testing.T) {
	const old, now = "checkout spec start! g1? build deploy", "checkout spec new? start! g1? build deploy"
	text := changedAt("new", "new") + rerunKeeps("new") + ` Trigger step "start" then starts its jobs again.`
	t.Run("a retry", func(t *testing.T) {
		e, job, run := atBuild(t, gateShape{steps: old, retries: 1})
		failsAt(t, e, run, "build")
		changePipeline(t, e, gateShape{steps: now, retries: 1})
		stopsWith(t, e, job, text)
	})
	t.Run("a person", func(t *testing.T) {
		e, job, run := atBuild(t, gated(old))
		failsAt(t, e, run, "build")
		changePipeline(t, e, gated(now))
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "build"})
		refusesWith(t, err, small(text))
		answersAre(t, e, job, engine.Answers{RerunSteps: []string{"spec", "new"}})
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "new"})
		startsAt(t, e, "new")
	})
	t.Run("the trigger step did not run yet", func(t *testing.T) {
		e, job, run := atBuild(t, gated("checkout spec g1? build start! deploy"))
		failsAt(t, e, run, "build")
		changePipeline(t, e, gated("checkout spec new? g1? build start! deploy"))
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "build"})
		refusesWith(t, err, small(newGateLeftOut))
	})
}

func TestAChangeOfARunWithNoStepsNeedsEachApprovalAgain(t *testing.T) {
	forget := func(t *testing.T, db *database.DB) {
		t.Helper()
		if _, err := databasetest.SQL(db).ExecContext(t.Context(), `UPDATE runs SET steps=''`); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a failed job", func(t *testing.T) {
		db := databasetest.OpenSQLite(t)
		e, job := waitingOn(t, db, gated(bothGates), "g1")
		approve(t, e, job)
		failsAt(t, e, startsAt(t, e, "build"), "build")
		forget(t, db)
		answersAre(t, e, job, engine.Answers{RerunSteps: []string{"spec", "g1"}})
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "build"})
		refusesWith(t, err, `nobody approved gate "g1" for this change.`+rerunKeeps("spec"))
	})
	t.Run("a waiting job", func(t *testing.T) {
		db := databasetest.OpenSQLite(t)
		e, job := waitingOn(t, db, gated(bothGates), "g1")
		forget(t, db)
		answersAre(t, e, job, engine.Answers{ApprovalRefused: `Nobody approved gate "g1" for this change.` + sendBackKeeps("spec"), SendBackTo: "spec"})
	})
}

func TestTheEngineThatQueuesTheRunJudgesIt(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	other := enginetest.New(t, engine.Options{Store: e.Store, Snapshots: e.Snapshots, Live: livetest.New(live.Settings{Factory: gated(newGate).load(t), RunTimeout: e.Live.Settings().RunTimeout, Handle: "bot-one"})})
	approve(t, e, job)
	queueRuns(t, e)
	run, queued, err := storeOf(e).QueuedRunOf(t.Context(), job.ID)
	if err != nil || !queued {
		t.Fatalf("run = %+v, %v, %v, want one in the queue", run, queued, err)
	}
	want := []jobs.Step{{Name: "checkout"}, {Name: "spec"}, {Name: "g1", Gate: true}, {Name: "build"}, {Name: "g2", Gate: true}, {Name: "deploy"}}
	if !slices.Equal(run.Steps, want) {
		t.Fatalf("the run has steps %v, want those of the engine that queued it, %v", run.Steps, want)
	}
	loseRunner(t, e, assign(t, e))
	later(other, time.Hour)
	stopsWith(t, other, job, newGateLeftOut)
}

func TestAJobWithNoStepsSaysWhichTriggerStepCanStartItsJobsAgain(t *testing.T) {
	const again = ` Trigger step "start" then starts its jobs again.`
	db := databasetest.OpenSQLite(t)
	e, job := waitingOn(t, db, gated("checkout spec start! g1? build tell! deploy"), "g1")
	if _, err := databasetest.SQL(db).ExecContext(t.Context(), `UPDATE runs SET steps=''`); err != nil {
		t.Fatal(err)
	}
	answersAre(t, e, job, engine.Answers{ApprovalRefused: `Nobody approved gate "g1" for this change.` + sendBackKeeps("spec") + again, SendBackTo: "spec"})
	if err := sendBack(t, e, job); err != nil {
		t.Fatal(err)
	}
	startsAt(t, e, "spec")
}

func TestAnApprovalNeedsACheckpointOfItsGate(t *testing.T) {
	for _, step := range []string{"spec", "build", "g2", ""} {
		e, job := jobWithGates(t, gated(bothGates))
		run := startsAt(t, e, "")
		complete(t, e, run.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "sha1"}})
		_, err := e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
		if err == nil || !strings.HasPrefix(err.Error(), `nobody approved gate "g1" for this change.`) {
			t.Errorf("an approval of a change that stopped at %q = %v, want it refused", step, err)
		}
	}
}

func TestASendBackStartsNoJobsOfATriggerStepAgain(t *testing.T) {
	e, job := waitingAt(t, gated("checkout spec start! g1? build"), "g1")
	changePipeline(t, e, gateShape{steps: "checkout spec g1? start! build", sendBack: map[string]string{"g1": "spec"}})
	answersAre(t, e, job, engine.Answers{ApprovalRefused: changedAt("g1", "g1") + putBack})
}

func TestNewCommitsAfterAnApprovalAskForARunFromTheStart(t *testing.T) {
	const noSuchStep, fromTheStart = "nowhere", "Run the job again from its first step, without its saved change."
	e, job := waitingAt(t, gated(bothGates), "g1")
	pushed := func(commit string) {
		fakeForge(e).SetCommit(job.Repo, commit, nil)
		fakeForge(e).SetBranch(job.Repo, job.Branch(), commit)
	}
	runAgainFrom := func(step string) error {
		_, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: step})
		return err
	}
	pushed("before")
	approve(t, e, job)
	queueRuns(t, e)
	pushed("after")
	refusedAtTheClaim(t, e, job, "Commits were pushed to "+job.Branch()+" after its gate was approved, so the approval no longer counts. Run the job again to have the new commits approved.")

	if got := answersOf(t, e, job); got.RerunFrom != "" {
		t.Errorf("the job runs again from %q, but its text says %q", got.RerunFrom, lastMessage(t, e, job.ID))
	}
	if err := runAgainFrom(noSuchStep); err == nil || !strings.HasSuffix(err.Error(), fromTheStart) {
		t.Errorf("err = %v, want it to end with %q", err, fromTheStart)
	}

	if err := runAgainFrom(""); err != nil {
		t.Fatal(err)
	}
	failsAt(t, e, startsAt(t, e, ""), "spec")
	if got := answersOf(t, e, job); got.RerunFrom != "spec" {
		t.Errorf("the job runs again from %q, want spec, because the new run read the new commits", got.RerunFrom)
	}
}

func TestAForgeThatDoesNotAnswerLeavesTheStepOfARerun(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	approve(t, e, job)
	queueRuns(t, e)
	fakeForge(e).BlobsFunc = func(context.Context, forge.RepoRef, string, []string) (string, map[string]string, error) {
		return "", nil, forge.Classify(forge.Transient, errors.New("HTTP 502"))
	}
	if run := assign(t, e); run != nil || !strings.Contains(lastMessage(t, e, job.ID), "could not check the approval of the gate") {
		t.Fatalf("run = %+v and the job says %q, want it refused for the forge", run, lastMessage(t, e, job.ID))
	}
	if got := answersOf(t, e, job); got.RerunFrom != "g1" {
		t.Errorf("the job runs again from %q, want g1", got.RerunFrom)
	}
}

func TestARefusedAccessLeavesTheStepOfARerun(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	approve(t, e, job)
	queueRuns(t, e)
	e.Access = &fakeAccess{answer: mayNotWrite}
	if run := assign(t, e); run != nil || !strings.Contains(lastMessage(t, e, job.ID), mayNotWrite.Reason) {
		t.Fatalf("run = %+v and the job says %q, want it refused for the access", run, lastMessage(t, e, job.ID))
	}
	if got := answersOf(t, e, job); got.RerunFrom != "g1" {
		t.Errorf("the job runs again from %q, want g1", got.RerunFrom)
	}
}
