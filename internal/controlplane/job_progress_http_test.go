package controlplane_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/runs"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

var (
	stepsStartedAt = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	eventsAt       = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
)

func progressOf(page *tsunev1.GetJobResponse) string {
	var steps []string
	for _, step := range page.Progress {
		steps = append(steps, step.Name+":"+strings.ToLower(strings.TrimPrefix(step.State.String(), "STEP_STATE_")))
	}
	return strings.Join(steps, " ")
}

func wantProgress(t *testing.T, when string, page *tsunev1.GetJobResponse, want string) {
	t.Helper()
	if got := progressOf(page); got != want {
		t.Fatalf("%s: progress = %q\nwant %q", when, got, want)
	}
}

func ranSteps(completion runnerv1.Completion, steps ...string) runnerv1.Completion {
	completion.Stages = nil
	for index, step := range steps {
		name, state, _ := strings.Cut(step, ":")
		stage := runnerv1.StageResult{Name: name, Kind: "step", State: state}
		switch state {
		case runnerv1.StageOutcomeResumed:
			stage.State, stage.Outcome = runnerv1.StageSkipped, runnerv1.StageOutcomeResumed
		case runnerv1.StageSkipped, runnerv1.StageWaiting:
		default:
			stage.StartedAt, stage.DurationMillis = stepsStartedAt.Add(time.Duration(index)*time.Minute), 5000
		}
		completion.Stages = append(completion.Stages, stage)
	}
	return completion
}

func pausedAfterTheSpec() runnerv1.Completion {
	return ranSteps(pausedAtTheSpec("Go?"), "checkout:succeeded", "spec:succeeded", "approve-spec:waiting", "implement:skipped", "publish:skipped")
}

func TestGetJobSaysWhichStepWorksWhileARunWorks(t *testing.T) {
	p := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(gated())})
	runner := p.NewRunner(t, "runner-1")
	job := p.StartJob(t, planetest.NewJob("works")).Id
	const pending = "checkout:pending spec:pending approve-spec:pending implement:pending publish:pending"
	wantProgress(t, "in the queue", p.Job(t, job), pending)
	run := runner.Next(t).RunID
	wantProgress(t, "with a runner and no step", p.Job(t, job), pending)

	sendEvents(t, runner, run, stepEvent(1, "checkout"), outputEvent(2, "stdout", "Cloning\n"), stepEvent(3, "spec"), outputEvent(4, "stdout", contract.ActionPrefix+"Read .env\nno new line"))
	page := p.Job(t, job)
	wantProgress(t, "at its second step", page, "checkout:succeeded spec:running approve-spec:pending implement:pending publish:pending")
	for index, want := range []*tsunev1.StepProgress{
		{Name: "checkout", State: tsunev1.StepState_STEP_STATE_SUCCEEDED, RunId: run},
		{Name: "spec", State: tsunev1.StepState_STEP_STATE_RUNNING, StartedAt: timestamppb.New(eventsAt), RunId: run},
	} {
		if !proto.Equal(page.Progress[index], want) {
			t.Errorf("step = %v, want %v and nothing that the step printed", page.Progress[index], want)
		}
	}
	if len(page.Runs) != 1 || len(page.Runs[0].Steps) != 0 {
		t.Errorf("runs = %v, want one run with no results before it ends", page.Runs)
	}
}

func TestGetJobKeepsTheStepsBeforeAGate(t *testing.T) {
	p := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(gated())})
	runner := p.NewRunner(t, "runner-1")
	job := p.StartJob(t, planetest.NewJob("gate")).Id
	first := runner.Next(t).RunID
	runner.Complete(t, first, pausedAfterTheSpec())
	wantProgress(t, "at the gate", p.WaitForState(t, job, tsunev1.JobState_JOB_STATE_WAITING), "checkout:succeeded spec:succeeded approve-spec:waiting implement:pending publish:pending")

	planetest.Must(t, p.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job})
	wantProgress(t, "after the approval", p.Job(t, job), "checkout:succeeded spec:succeeded approve-spec:approved implement:pending publish:pending")
	resumed := runner.Next(t)
	sendEvents(t, runner, resumed.RunID, stepEvent(1, "checkout"))
	page := p.Job(t, job)
	wantProgress(t, "at the checkout of the next run", page, "checkout:running spec:succeeded approve-spec:approved implement:pending publish:pending")
	if implement := page.Progress[3]; implement.RunId != "" {
		t.Errorf("implement = %v, want no run before it starts", implement)
	}
	if step := page.Progress[0]; step.RunId != resumed.RunID || !step.StartedAt.AsTime().Equal(eventsAt) || step.Duration != nil {
		t.Errorf("checkout = %v, want the next run and its start, and no time that it took before", step)
	}

	runner.Complete(t, resumed.RunID, ranSteps(planetest.Succeeded("Built."), "checkout:succeeded", "spec:resumed", "approve-spec:resumed", "implement:succeeded", "publish:succeeded"))
	page = p.WaitForState(t, job, tsunev1.JobState_JOB_STATE_DONE)
	wantProgress(t, "at the end", page, "checkout:succeeded spec:succeeded approve-spec:approved implement:succeeded publish:succeeded")
	ran := func(run, name string, state tsunev1.StepState, minute int) *tsunev1.StepProgress {
		return &tsunev1.StepProgress{RunId: run, Name: name, State: state, StartedAt: timestamppb.New(stepsStartedAt.Add(time.Duration(minute) * time.Minute)), Duration: durationpb.New(5 * time.Second)}
	}
	for index, want := range []*tsunev1.StepProgress{
		ran(first, "checkout", tsunev1.StepState_STEP_STATE_SUCCEEDED, 0), ran(first, "spec", tsunev1.StepState_STEP_STATE_SUCCEEDED, 1),
		{Name: "approve-spec", State: tsunev1.StepState_STEP_STATE_APPROVED, RunId: first}, ran(resumed.RunID, "implement", tsunev1.StepState_STEP_STATE_SUCCEEDED, 3),
	} {
		if !proto.Equal(page.Progress[index], want) {
			t.Errorf("step = %v, want %v", page.Progress[index], want)
		}
	}
}

func TestGetJobSaysThatNobodyKnowsHowTheStepsOfALostRunnerEnded(t *testing.T) {
	clock := planetest.NewClock(time.Now())
	pipeline := gated()
	pipeline.Retry.RunnerLost.Backoff = new(100 * time.Millisecond)
	p := planetest.Start(t, planetest.Options{Clock: clock, Factory: planetest.Pipelines(pipeline), Intervals: controlplane.Intervals{Lease: 20 * time.Millisecond}})
	runner := p.NewRunner(t, "runner-1")
	job := p.StartJob(t, planetest.NewJob("lost")).Id
	run := runner.Next(t).RunID
	sendEvents(t, runner, run, stepEvent(1, "checkout"), stepEvent(2, "spec"))
	wantProgress(t, "before the runner is lost", p.Job(t, job), "checkout:succeeded spec:running approve-spec:pending implement:pending publish:pending")
	clock.Advance(11 * time.Minute)
	page := p.Job(t, job)
	for deadline := time.Now().Add(soon); page.Runs[0].State != tsunev1.RunState_RUN_STATE_INTERRUPTED; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("runs = %v, want the run interrupted", page.Runs)
		}
		page = p.Job(t, job)
	}
	wantProgress(t, "while the retry waits", page, "checkout:unknown spec:unknown approve-spec:pending implement:pending publish:pending")
	clock.Advance(time.Minute)
	p.Queued(t, job)
	if again := runner.Next(t); again.JobID != job || again.RunID == run {
		t.Fatalf("run = %+v, want another one of job %s", again, job)
	}
}

type parentAndLinked struct {
	*planetest.Plane
	parent, linked string
	runner         *planetest.Runner
}

func startsDeploy() factory.Pipeline {
	return factory.Pipeline{Name: "default", Steps: []runnerv1.Step{{Name: "build", Run: "true"}, {Name: "start-deploy", Trigger: &runnerv1.Trigger{Pipeline: "deploy"}}}}
}

func newParentAndLinked(t *testing.T) parentAndLinked {
	t.Helper()
	deploy := gated()
	deploy.Name = "deploy"
	return newParentAndLinkedTo(t, deploy)
}

func newParentAndLinkedTo(t *testing.T, deploy factory.Pipeline) parentAndLinked {
	t.Helper()
	p := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(startsDeploy(), deploy)})
	runner := p.NewRunner(t, "runner-1")
	id := p.StartJob(t, planetest.NewJob("parent")).Id
	started := planetest.Succeeded("Built.")
	started.Triggers = []runnerv1.TriggerRequest{{Step: "start-deploy", Pipeline: "deploy"}}
	runner.Complete(t, runner.Next(t).RunID, started)
	return parentAndLinked{p, id, p.WaitForChildren(t, id, 1)[0].Id, runner}
}

func (at parentAndLinked) wantSameSteps(t *testing.T, p *planetest.Plane, when, want string) {
	t.Helper()
	page := p.Job(t, at.linked)
	wantProgress(t, when, page, want)
	var own []*tsunev1.ChildStep
	for _, step := range page.Progress {
		own = append(own, &tsunev1.ChildStep{Name: step.Name, State: step.State, Duration: step.Duration, Error: step.Error})
	}
	if under := p.Job(t, at.parent).Children[0].Steps; !slices.EqualFunc(under, own, func(a, b *tsunev1.ChildStep) bool { return proto.Equal(a, b) }) {
		t.Errorf("%s: the parent shows %v, want what the job itself shows, %v", when, under, own)
	}
}

func TestALinkedJobShowsNoApprovalAfterItsPipelineLostTheStepThatItWentBackTo(t *testing.T) {
	at := newParentAndLinked(t)
	first := at.runner.Next(t).RunID
	at.runner.Complete(t, first, pausedAfterTheSpec())
	at.WaitForState(t, at.linked, tsunev1.JobState_JOB_STATE_WAITING)
	planetest.Must(t, at.Operator.Jobs.SendBackGate, &tsunev1.SendBackGateRequest{JobId: at.linked, Message: "Say why.", RunId: first})
	at.runner.Complete(t, at.runner.Next(t).RunID, ranSteps(runnerv1.Completion{State: string(runs.Failed), FailedStep: "spec"}, "checkout:succeeded", "spec:failed", "approve-spec:skipped", "implement:skipped", "publish:skipped"))
	at.WaitForState(t, at.linked, tsunev1.JobState_JOB_STATE_FAILED)
	const want = "checkout:succeeded spec:failed approve-spec:skipped implement:skipped publish:skipped"
	at.wantSameSteps(t, at.Plane, "with the pipeline of its runs", want)

	changed := gated()
	changed.Name, changed.SendBackTo = "deploy", nil
	changed.Steps = slices.DeleteFunc(changed.Steps, func(step runnerv1.Step) bool { return step.Name == "spec" })
	at.wantSameSteps(t, at.Beside(t, planetest.Options{Factory: planetest.Pipelines(startsDeploy(), changed)}), "with the pipeline of now", want)
}

func withTwoGates(name string) factory.Pipeline {
	return factory.Pipeline{
		Name:       name,
		SendBackTo: map[string]string{"approve-spec": "spec", "approve-prod": "implement"},
		Steps: []runnerv1.Step{
			{Name: "checkout", Run: "true"}, {Name: "spec", Run: "true"}, {Name: "approve-spec", Gate: &runnerv1.Gate{Message: "Build this spec?"}},
			{Name: "implement", Run: "true"}, {Name: "approve-prod", Gate: &runnerv1.Gate{Message: "Deploy it?"}}, {Name: "deploy", Run: "true"},
		},
	}
}

func withItsSpecGateLater(pipeline factory.Pipeline) factory.Pipeline {
	pipeline.Steps = slices.Clone(pipeline.Steps)
	pipeline.Steps[2], pipeline.Steps[3] = pipeline.Steps[3], pipeline.Steps[2]
	return pipeline
}

func stoppedAt(step, state string, steps ...string) runnerv1.Completion {
	completion := runnerv1.Completion{State: state, Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "1111111", Patch: []byte("patch")}}
	if state == string(runs.Waiting) {
		completion.GateStep = step
	} else {
		completion.FailedStep = step
	}
	return ranSteps(completion, steps...)
}

func approveThenSendBackThenRunAgain(t *testing.T, p *planetest.Plane, runner *planetest.Runner, job string) {
	t.Helper()
	runner.Complete(t, runner.Next(t).RunID, stoppedAt("approve-spec", string(runs.Waiting), "checkout:succeeded", "spec:succeeded", "approve-spec:waiting", "implement:skipped", "approve-prod:skipped", "deploy:skipped"))
	p.WaitForState(t, job, tsunev1.JobState_JOB_STATE_WAITING)
	planetest.Must(t, p.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job})
	second := runner.Next(t).RunID
	runner.Complete(t, second, stoppedAt("approve-prod", string(runs.Waiting), "checkout:succeeded", "spec:resumed", "approve-spec:resumed", "implement:succeeded", "approve-prod:waiting", "deploy:skipped"))
	p.WaitForState(t, job, tsunev1.JobState_JOB_STATE_WAITING)
	planetest.Must(t, p.Operator.Jobs.SendBackGate, &tsunev1.SendBackGateRequest{JobId: job, Message: "Do it again.", RunId: second})
	runner.Complete(t, runner.Next(t).RunID, stoppedAt("implement", string(runs.Failed), "checkout:succeeded", "spec:resumed", "approve-spec:resumed", "implement:failed", "approve-prod:skipped", "deploy:skipped"))
	p.WaitForState(t, job, tsunev1.JobState_JOB_STATE_FAILED)
	planetest.Must(t, p.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: "implement"})
}

const (
	approvedThenSentBack      = "checkout:succeeded spec:succeeded approve-spec:approved implement:pending approve-prod:pending deploy:pending"
	approvedThenSentBackMoved = "checkout:succeeded spec:succeeded implement:pending approve-spec:approved approve-prod:pending deploy:pending"
)

func TestALinkedJobShowsTheDecisionOfEachGateUnderItsParent(t *testing.T) {
	at := newParentAndLinkedTo(t, withTwoGates("deploy"))
	approveThenSendBackThenRunAgain(t, at.Plane, at.runner, at.linked)
	at.wantSameSteps(t, at.Plane, "with the pipeline of its runs", approvedThenSentBack)
	moved := at.Beside(t, planetest.Options{Factory: planetest.Pipelines(startsDeploy(), withItsSpecGateLater(withTwoGates("deploy")))})
	at.wantSameSteps(t, moved, "after the pipeline moved a gate", approvedThenSentBackMoved)
}
