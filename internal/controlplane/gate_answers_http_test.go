package controlplane_test

import (
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/runs"
)

const (
	bothGates = "checkout spec g1? build g2? deploy"
	newGate   = "checkout spec new? g1? build g2? deploy"
)

func pipelineOf(names string) factory.Pipeline {
	pipeline := factory.Pipeline{Name: "default"}
	for _, name := range strings.Fields(names) {
		step := runnerv1.Step{Name: name, Run: "true"}
		if gate, ok := strings.CutSuffix(name, "?"); ok {
			step = runnerv1.Step{Name: gate, Gate: &runnerv1.Gate{Message: "Is it fine?"}}
		}
		pipeline.Steps = append(pipeline.Steps, step)
	}
	return pipeline
}

type gatePlane struct {
	*planetest.Plane
	runner *planetest.Runner
}

func newGatePlane(t *testing.T) gatePlane {
	t.Helper()
	p := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(pipelineOf(bothGates))})
	return gatePlane{p, p.NewRunner(t, "runner-1")}
}

func (at gatePlane) with(t *testing.T, names string) *planetest.Plane {
	t.Helper()
	return at.Beside(t, planetest.Options{Factory: planetest.Pipelines(pipelineOf(names))})
}

func (at gatePlane) next(t *testing.T, job string) string {
	t.Helper()
	run := at.runner.Next(t)
	if run.JobID != job {
		t.Fatalf("run = %+v, want one of job %s", run, job)
	}
	return run.RunID
}

func (at gatePlane) waits(t *testing.T, job, gate string) {
	t.Helper()
	at.runner.Complete(t, at.next(t, job), runnerv1.Completion{State: string(runs.Waiting), GateStep: gate, Checkpoint: &runnerv1.Checkpoint{FailedStep: gate, HeadSHA: "1111111"}})
	at.WaitForState(t, job, tsunev1.JobState_JOB_STATE_WAITING)
}

func (at gatePlane) fails(t *testing.T, job, step string) {
	t.Helper()
	at.runner.Complete(t, at.next(t, job), runnerv1.Completion{State: string(runs.Failed), Error: "exit 1", FailedStep: step, Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "1111111"}})
	at.WaitForState(t, job, tsunev1.JobState_JOB_STATE_FAILED)
}

func (at gatePlane) atTheGate(t *testing.T, key string) string {
	t.Helper()
	job := at.StartJob(t, planetest.NewJob(key)).Id
	at.waits(t, job, "g1")
	return job
}

func (at gatePlane) failedAtBuild(t *testing.T, key string) string {
	t.Helper()
	job := at.atTheGate(t, key)
	planetest.Must(t, at.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job})
	at.fails(t, job, "build")
	return job
}

func TestAWaitingJobSaysWhetherAnApprovalCounts(t *testing.T) {
	at := newGatePlane(t)
	for name, test := range map[string]struct{ now, refused, back string }{
		"no change":  {bothGates, "", ""},
		"a new gate": {newGate, `The pipeline changed at step "new" since this job saved its change, and no approval of gate "new" covers that. Send back, with a message, keeps the change and goes on from step "new".`, "new"},
		"the gate has a new name": {"checkout spec g1b? build g2? deploy",
			`Gate step "g1" is no longer in the pipeline. Send back, with a message, keeps the change and goes on from step "g1b".`, "g1b"},
	} {
		t.Run(name, func(t *testing.T) {
			job := at.atTheGate(t, name)
			now := at.with(t, test.now)
			shown := planetest.Must(t, now.Operator.Jobs.GetJob, &tsunev1.GetJobRequest{JobId: job})
			if gate := shown.Job.Gate; gate.ApprovalRefused != test.refused || gate.SendBackTo != test.back || len(shown.RerunSteps) != 0 {
				t.Errorf("gate = %+v with steps %v, want the refusal %q and a send back to %q", gate, shown.RerunSteps, test.refused, test.back)
			}
			_, err := planetest.Call(t, now.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job})
			if test.refused == "" {
				if err != nil {
					t.Errorf("an approval = %v, want it to count", err)
				}
				at.fails(t, job, "build")
				return
			}
			if planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.HasSuffix(err.Error(), test.refused[1:]) {
				t.Errorf("an approval = %v, want FAILED_PRECONDITION with the text of the page", err)
			}
			if sent, err := planetest.Call(t, now.Operator.Jobs.SendBackGate, &tsunev1.SendBackGateRequest{JobId: job, Message: "Look at it again."}); err != nil {
				t.Errorf("a send back = %+v, %v, want it to count", sent, err)
			}
			if sent := at.Job(t, job).Job; sent.State != tsunev1.JobState_JOB_STATE_QUEUED {
				t.Errorf("the job is %s, want it back in the queue", sent.State)
			}
			planetest.Must(t, at.Operator.Jobs.CancelJob, &tsunev1.CancelJobRequest{JobId: job})
		})
	}
}

func TestAFailedJobListsTheStepsThatItRunsAgainFrom(t *testing.T) {
	at := newGatePlane(t)
	for name, test := range map[string]struct {
		now   string
		steps []string
	}{
		"no change":               {bothGates, []string{"spec", "g1", "build"}},
		"a new gate":              {newGate, []string{"spec", "new"}},
		"the step has a new name": {"checkout spec g1? compile g2? deploy", []string{"spec", "g1", "compile"}},
	} {
		t.Run(name, func(t *testing.T) {
			job := at.failedAtBuild(t, name)
			now := at.with(t, test.now)
			shown := planetest.Must(t, now.Operator.Jobs.GetJob, &tsunev1.GetJobRequest{JobId: job})
			if !slices.Equal(shown.RerunSteps, test.steps) {
				t.Fatalf("the job runs again from %v, want %v", shown.RerunSteps, test.steps)
			}
			for _, step := range pipelineOf(test.now).Steps {
				if slices.Contains(test.steps, step.Name) {
					continue
				}
				if again, err := planetest.Call(t, now.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: step.Name}); err == nil {
					t.Errorf("a rerun from %s = %+v, want it refused", step.Name, again)
				}
			}
			tried := test.steps
			if test.now != bothGates {
				tried = tried[len(tried)-1:]
			}
			for i, step := range tried {
				if i > 0 {
					job = at.failedAtBuild(t, name+" "+step)
				}
				if _, err := planetest.Call(t, now.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: step}); err != nil {
					t.Errorf("a rerun from %s = %v, want it to count", step, err)
				}
				planetest.Must(t, at.Operator.Jobs.CancelJob, &tsunev1.CancelJobRequest{JobId: job})
			}
		})
	}
}

func TestAJobThatWorksOrIsDoneOffersNoSteps(t *testing.T) {
	at := newGatePlane(t)
	job := at.StartJob(t, planetest.NewJob("works")).Id
	offersNothing := func(state tsunev1.JobState) {
		t.Helper()
		shown := at.WaitForState(t, job, state)
		if len(shown.RerunSteps) != 0 || shown.Job.Gate.GetApprovalRefused() != "" || shown.Job.Gate.GetSendBackTo() != "" {
			t.Errorf("a job in state %s offers %v with gate %+v, want nothing", state, shown.RerunSteps, shown.Job.Gate)
		}
	}
	run := at.next(t, job)
	offersNothing(tsunev1.JobState_JOB_STATE_RUNNING)
	done := planetest.Succeeded("Done.")
	done.Report.Outcome = runnerv1.OutcomeNoChange
	at.runner.Complete(t, run, done)
	offersNothing(tsunev1.JobState_JOB_STATE_DONE)
}

func TestThePageOfAnEvalJobLoadsWithNoCandidate(t *testing.T) {
	for name, state := range map[string]tsunev1.JobState{"at a gate": tsunev1.JobState_JOB_STATE_WAITING, "after a failure": tsunev1.JobState_JOB_STATE_FAILED} {
		t.Run(name, func(t *testing.T) {
			p := planetest.Start(t, planetest.Options{})
			at := gatePlane{p, p.NewRunner(t, "runner-1")}
			original := changesCode(t, p, at.runner, "eval-original", "", strings.Repeat("f", 40))
			started, err := startEval(t, p, &tsunev1.StartEvalRequest{JobIds: []string{original}, Trials: 1, FactoryFiles: map[string]string{
				"pipelines/default.yaml": "description: Candidate.\nsteps:\n  - name: checkout\n    run: checkout.sh\n  - name: spec\n    run: spec.sh\n  - name: g1\n    gate:\n      message: Is it fine?\n      send_back_to: spec\n  - name: deploy\n    run: deploy.sh\n",
			}})
			if err != nil {
				t.Fatal(err)
			}
			job := started.Jobs[0].EvalJobId
			if state == tsunev1.JobState_JOB_STATE_WAITING {
				at.waits(t, job, "g1")
			} else {
				at.fails(t, job, "spec")
			}
			before := p.Job(t, job)
			if len(before.Steps) != 4 || before.Job.Gate.GetApprovalRefused() != "" {
				t.Fatalf("job = %+v, want the steps of its candidate", before)
			}
			if _, err := databasetest.SQL(p.Stores.Database).ExecContext(t.Context(), `DELETE FROM factory_snapshots`); err != nil {
				t.Fatal(err)
			}
			shown, err := planetest.Call(t, p.Beside(t, planetest.Options{}).Operator.Jobs.GetJob, &tsunev1.GetJobRequest{JobId: job})
			if err != nil {
				t.Fatalf("the page of the job = %v, want it to load", err)
			}
			if len(shown.Steps) != 0 || len(shown.RerunSteps) != 0 || shown.Job.Gate.GetSendBackTo() != "" || len(shown.Job.Gate.GetTriggers()) != 0 {
				t.Errorf("job = %+v, want no steps", shown)
			}
			refused := shown.Job.Gate.GetApprovalRefused()
			if waits := state == tsunev1.JobState_JOB_STATE_WAITING; waits != strings.HasPrefix(refused, "This eval job cannot run its candidate factory") {
				t.Errorf("approval_refused = %q", refused)
			}
		})
	}
}
