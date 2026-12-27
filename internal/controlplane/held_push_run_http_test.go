package controlplane_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

type heldPushes struct {
	*planetest.Plane
	planetest.Team
	runner *planetest.Runner
}

func newHeldPushes(t *testing.T) heldPushes {
	t.Helper()
	p := planetest.Start(t, planetest.Options{Factory: planetest.Steps(
		runnerv1.Step{Name: "checkout", Run: "true"}, runnerv1.Step{Name: "implement", Run: "true"},
		runnerv1.Step{Name: "publish", Run: "true"}, runnerv1.Step{Name: "release", Run: "true"},
	)})
	at := heldPushes{p, p.NewTeam(t), p.NewRunner(t, "runner-1")}
	at.GitHub.SetPermission(2, "write")
	return at
}

func (at heldPushes) hold(t *testing.T, job, step, finding string, saved bool) (run string) {
	t.Helper()
	taken := at.runner.Next(t)
	if taken.JobID != job {
		t.Fatalf("run = %+v, want one of job %s", taken, job)
	}
	held := runnerv1.Completion{State: string(runs.Failed), Error: "step " + step + ": exit 1", FailedStep: step, PushHeld: &runnerv1.PushHeld{Findings: []string{finding}}}
	if saved {
		held.Checkpoint = &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "1111111", Patch: []byte(finding)}
	}
	at.runner.Complete(t, taken.RunID, held)
	at.WaitForState(t, job, tsunev1.JobState_JOB_STATE_FAILED)
	return taken.RunID
}

func (at heldPushes) heldOnce(t *testing.T, key, step string) (job, run string) {
	t.Helper()
	job = at.StartJob(t, planetest.NewJob(key)).Id
	return job, at.hold(t, job, step, "changes protected path go.mod", true)
}

func (at heldPushes) heldAgain(t *testing.T, job, step string, saved bool) (run string) {
	t.Helper()
	planetest.Must(t, at.Admin.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: "implement"})
	return at.hold(t, job, step, "changes protected path go.sum", saved)
}

func (at heldPushes) stillHolds(t *testing.T, job, run, step string, count int) {
	t.Helper()
	got := at.Job(t, job)
	if got.Job.State != tsunev1.JobState_JOB_STATE_FAILED || got.Job.HeldPush.GetRunId() != run || got.Job.HeldPush.GetStep() != step || len(got.Runs) != count {
		t.Errorf("job = %s with held push %v and %d runs, want it failed with the push of run %s held at %s and %d runs", got.Job.State, got.Job.HeldPush, len(got.Runs), run, step, count)
	}
}

func allowPush(ctx context.Context, client *planetest.Client, job, step, run string) error {
	_, err := client.Jobs.RerunJob(ctx, connect.NewRequest(&tsunev1.RerunJobRequest{JobId: job, FromStep: step, AllowHeldPush: true, RunId: run}))
	return err
}

func refusedAsReadBefore(t *testing.T, what string, err error) {
	t.Helper()
	if planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "ran again since you read") {
		t.Errorf("%s: err = %v, want FAILED_PRECONDITION that says that the job ran again since you read its findings", what, err)
	}
}

func TestAnAllowanceFromAnOldPageDoesNotAllowThePushOfTheNextRun(t *testing.T) {
	at := newHeldPushes(t)
	job, first := at.heldOnce(t, "held-twice", "publish")
	second := at.heldAgain(t, job, "publish", true)
	_, other := at.heldOnce(t, "other", "publish")
	for name, read := range map[string]string{
		"the earlier run": first, "the run of another job": other, "a run that does not exist": strings.Repeat("a", len(second)),
		"text that is no ID": "'; DROP TABLE runs; --", "a space": " ", "a NUL": "\x00", "a long text": strings.Repeat("x", 100_000), "the job's ID": job,
	} {
		refusedAsReadBefore(t, name, allowPush(t.Context(), at.Member.Client, job, "publish", read))
	}
	at.stillHolds(t, job, second, "publish", 2)
	for _, action := range []string{"job.push_allowed", "job.rerun"} {
		if audited(at.Plane, action, job, "dev") {
			t.Errorf("the audit log has %s by dev, and no allowance counted", action)
		}
	}

	if err := allowPush(t.Context(), at.Member.Client, job, "publish", second); err != nil {
		t.Fatalf("the allowance of someone who read the findings = %v", err)
	}
	if !audited(at.Plane, "job.push_allowed", job, "dev") {
		t.Error("no audit record job.push_allowed by dev")
	}
	run := at.runner.Next(t)
	if run.PushAllowedBy != "dev" || !slices.Equal(run.PushAllowed, []string{"changes protected path go.sum"}) || run.Checkpoint == nil || string(run.Checkpoint.Patch) != "changes protected path go.sum" {
		t.Errorf("the run may push %q for %q from %+v, want the change that dev read", run.PushAllowed, run.PushAllowedBy, run.Checkpoint)
	}
}

func TestAnAllowanceFromAnOldPageSaysSoAlsoWhenTheChangeOfTheNextRunWasNotSaved(t *testing.T) {
	at := newHeldPushes(t)
	job, first := at.heldOnce(t, "not-saved", "publish")
	second := at.heldAgain(t, job, "publish", false)
	refusedAsReadBefore(t, "the earlier run", allowPush(t.Context(), at.Member.Client, job, "publish", first))
	if err := allowPush(t.Context(), at.Member.Client, job, "publish", second); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "no saved checkpoint") {
		t.Errorf("the run that saved nothing: err = %v, want FAILED_PRECONDITION that names the checkpoint", err)
	}
	at.stillHolds(t, job, second, "publish", 2)
}

func TestAnAllowanceFromAnOldPageSaysSoAlsoWhenTheNextPushWasHeldAtAnotherStep(t *testing.T) {
	for name, steps := range map[string][2]string{"a later step": {"publish", "release"}, "an earlier step": {"release", "publish"}} {
		t.Run(name, func(t *testing.T) {
			at := newHeldPushes(t)
			job, first := at.heldOnce(t, "two-pushes", steps[0])
			second := at.heldAgain(t, job, steps[1], true)
			for _, step := range steps {
				refusedAsReadBefore(t, "from "+step, allowPush(t.Context(), at.Member.Client, job, step, first))
			}
			at.stillHolds(t, job, second, steps[1], 2)
		})
	}
}

func TestAnAllowanceThatNamesNoRunIsRefused(t *testing.T) {
	at := newHeldPushes(t)
	job, run := at.heldOnce(t, "no-run", "publish")
	for name, body := range map[string]map[string]any{
		"no run":       {"jobId": job, "fromStep": "publish", "allowHeldPush": true},
		"an empty run": {"jobId": job, "fromStep": "publish", "allowHeldPush": true, "runId": ""},
		"another step": {"jobId": job, "fromStep": "implement", "allowHeldPush": true},
	} {
		answer := at.Member.Post(t, "/api/tsune.v1.JobService/RerunJob", body)
		if answer.Status != http.StatusBadRequest || !strings.Contains(string(answer.Body), "invalid_argument") {
			t.Errorf("%s: answer = %d: %s, want 400 with invalid_argument", name, answer.Status, answer.Body)
		}
		for _, want := range []string{"allow_held_push", "run_id", "load the page again"} {
			if !strings.Contains(string(answer.Body), want) {
				t.Errorf("%s: answer = %s, want it to say %q", name, answer.Body, want)
			}
		}
	}
	at.stillHolds(t, job, run, "publish", 1)
	if audited(at.Plane, "job.push_allowed", job, "dev") {
		t.Error("the audit log has job.push_allowed by dev, and no allowance counted")
	}
}

func TestAHeldPushThatNamesNoRunNeedsARerunFromItsStep(t *testing.T) {
	at := newHeldPushes(t)
	job, first := at.heldOnce(t, "held-before", "publish")
	if _, err := at.Stores.Database.Pool().ExecContext(t.Context(), `UPDATE jobs SET push_held='{"step":"publish","findings":["changes protected path go.mod"]}'`); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"implement", "publish", "release"} {
		err := allowPush(t.Context(), at.Member.Client, job, step, first)
		if planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "run the job again from the step that held it") {
			t.Errorf("from %s: err = %v, want FAILED_PRECONDITION that says to run the job again from the step that held the push", step, err)
		}
	}
	at.stillHolds(t, job, "", "publish", 1)
	if audited(at.Plane, "job.push_allowed", job, "dev") {
		t.Error("the audit log has job.push_allowed by dev, and no allowance counted")
	}

	planetest.Must(t, at.Member.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: "publish"})
	second := at.hold(t, job, "publish", "changes protected path go.mod", true)
	if err := allowPush(t.Context(), at.Member.Client, job, "publish", second); err != nil {
		t.Errorf("after the job ran again, the allowance of the push of its new run = %v", err)
	}
}

func TestARerunThatAllowsNoPushTakesNoRun(t *testing.T) {
	at := newHeldPushes(t)
	job, run := at.heldOnce(t, "plain", "publish")
	_, other := at.heldOnce(t, "other", "publish")
	for _, step := range []string{"", "publish"} {
		for _, read := range []string{run, other, " "} {
			_, err := planetest.Call(t, at.Member.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: step, RunId: read})
			if planetest.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "run_id") || !strings.Contains(err.Error(), "allow_held_push") {
				t.Errorf("a rerun from %q with run %q: err = %v, want INVALID_ARGUMENT that names run_id and allow_held_push", step, read, err)
			}
		}
	}
	at.stillHolds(t, job, run, "publish", 1)
	planetest.Must(t, at.Member.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: "publish"})
	if next := at.runner.Next(t); next.PushAllowedBy != "" || len(next.PushAllowed) != 0 {
		t.Errorf("a plain rerun may push %q for %q, want nothing allowed", next.PushAllowed, next.PushAllowedBy)
	}
}

func TestEachHeldPushNamesItsRun(t *testing.T) {
	at := newHeldPushes(t)
	once, onceRun := at.heldOnce(t, "once", "publish")
	twice, _ := at.heldOnce(t, "twice", "publish")
	twiceRun := at.heldAgain(t, twice, "publish", true)
	want := map[string]string{once: onceRun, twice: twiceRun}

	check := func(t *testing.T, jobs []*tsunev1.Job) {
		t.Helper()
		if len(jobs) != len(want) {
			t.Fatalf("%d jobs, want %d", len(jobs), len(want))
		}
		for _, job := range jobs {
			if got := job.HeldPush.GetRunId(); got != want[job.Id] {
				t.Errorf("the held push of job %s names the run %q, want %q", job.Id, got, want[job.Id])
			}
		}
	}
	for name, view := range map[string]tsunev1.JobListView{
		"list": tsunev1.JobListView_JOB_LIST_VIEW_LIST, "board": tsunev1.JobListView_JOB_LIST_VIEW_BOARD, "inbox": tsunev1.JobListView_JOB_LIST_VIEW_INBOX,
	} {
		t.Run(name, func(t *testing.T) {
			check(t, planetest.Must(t, at.Member.Jobs.ListJobs, &tsunev1.ListJobsRequest{View: view}).Jobs)
		})
	}
	t.Run("each job", func(t *testing.T) {
		var jobs []*tsunev1.Job
		for id := range want {
			jobs = append(jobs, at.Job(t, id).Job)
		}
		check(t, jobs)
	})
}

func TestAnAllowanceAfterSomebodyElseAllowedThePushIsRefused(t *testing.T) {
	at := newHeldPushes(t)
	job, run := at.heldOnce(t, "allowed", "publish")
	if err := allowPush(t.Context(), at.Admin.Client, job, "publish", run); err != nil {
		t.Fatal(err)
	}
	if err := allowPush(t.Context(), at.Member.Client, job, "publish", run); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "still running") {
		t.Errorf("while the allowed run works: err = %v, want FAILED_PRECONDITION that says that the job is still running", err)
	}
	at.runner.Complete(t, at.runner.Next(t).RunID, runnerv1.Completion{
		State: string(runs.Failed), Error: "step publish: exit 1", FailedStep: "publish", Checkpoint: &runnerv1.Checkpoint{FailedStep: "publish", HeadSHA: "2222222", Patch: []byte("p")},
	})
	at.WaitForState(t, job, tsunev1.JobState_JOB_STATE_FAILED)
	if err := allowPush(t.Context(), at.Member.Client, job, "publish", run); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "no push was held") {
		t.Errorf("after the allowed run failed: err = %v, want FAILED_PRECONDITION that says that no push was held", err)
	}
	if audited(at.Plane, "job.push_allowed", job, "dev") {
		t.Error("the audit log has job.push_allowed by dev, and only boss allowed the push")
	}
}

func TestOneOfTwoAllowancesAtTheSameMomentCounts(t *testing.T) {
	at := newHeldPushes(t)
	job, run := at.heldOnce(t, "at-once", "publish")
	clients := []*planetest.Client{at.Admin.Client, at.Member.Client}
	errs := make([]error, len(clients))
	start := make(chan struct{})
	var asked sync.WaitGroup
	for i, client := range clients {
		asked.Go(func() {
			<-start
			errs[i] = allowPush(t.Context(), client, job, "publish", run)
		})
	}
	close(start)
	asked.Wait()
	counted := 0
	for _, err := range errs {
		if err == nil {
			counted++
		} else if planetest.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("err = %v, want FAILED_PRECONDITION", err)
		}
	}
	if counted != 1 {
		t.Errorf("%d allowances counted, want 1", counted)
	}
}

func TestSomeoneWhoMayNotWriteLearnsNothingAboutTheHeldPush(t *testing.T) {
	at := newHeldPushes(t)
	job, first := at.heldOnce(t, "no-access", "publish")
	second := at.heldAgain(t, job, "publish", true)
	for _, permission := range []string{"read", "none"} {
		t.Run(permission, func(t *testing.T) {
			at.GitHub.SetPermission(2, permission)
			answers := map[string]bool{}
			for _, run := range []string{second, first, "no-such-run"} {
				for _, step := range []string{"publish", "release", "no-such-step"} {
					err := allowPush(t.Context(), at.Member.Client, job, step, run)
					if code := planetest.CodeOf(err); code != connect.CodePermissionDenied && code != connect.CodeNotFound {
						t.Fatalf("run %q from %s: err = %v, want no access", run, step, err)
					}
					answers[err.Error()] = true
				}
			}
			if len(answers) != 1 {
				t.Errorf("answers = %v, want one answer for every run and step", answers)
			}
		})
	}
	at.stillHolds(t, job, second, "publish", 2)
}
