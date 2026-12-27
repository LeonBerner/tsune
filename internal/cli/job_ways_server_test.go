package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

const (
	oneGate     = "checkout spec g1? build publish"
	noPipeline  = "none"
	fromTheText = "a step that no pipeline has"
)

var (
	stepOfAText    = regexp.MustCompile(`from step "([^"]+)"`)
	stepOfACommand = regexp.MustCompile(`tsune job rerun \S+ --from (\S+)`)
)

func pipelineOfSteps(names string) *factory.Factory {
	pipeline := factory.Pipeline{Name: "default"}
	if names == noPipeline {
		pipeline.Name = "other"
	}
	for _, name := range strings.Fields(names) {
		step := runnerv1.Step{Name: name, Run: "true"}
		if gate, ok := strings.CutSuffix(name, "?"); ok {
			step = runnerv1.Step{Name: gate, Gate: &runnerv1.Gate{Message: "Is it fine?"}}
		}
		pipeline.Steps = append(pipeline.Steps, step)
	}
	return planetest.Pipelines(pipeline)
}

type waysPlane struct {
	*planetest.Plane
	runner *planetest.Runner
	forge  *forgetest.Forge
}

func (at waysPlane) with(t *testing.T, pipeline string) *planetest.Plane {
	t.Helper()
	return at.Beside(t, planetest.Options{Factory: pipelineOfSteps(pipeline), Forges: at.forge.Forges(), Config: func(settings *config.Config) {
		if pipeline == noPipeline {
			settings.Server.DefaultPipeline = "other"
		}
	}})
}

func (at waysPlane) ends(t *testing.T, job string, state runs.State, step string, held *runnerv1.PushHeld) {
	t.Helper()
	ended := runnerv1.Completion{State: string(state), PushHeld: held, Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: judgedCommit, Patch: []byte(patchOfTheGate)}}
	want := stateFailed
	if state == runs.Waiting {
		ended.GateStep, want = step, stateWaiting
	} else {
		ended.FailedStep, ended.Error = step, "exit 1"
	}
	at.runner.Complete(t, at.runner.Next(t).RunID, ended)
	at.WaitForState(t, job, want)
}

func (at waysPlane) approves(t *testing.T, job string) {
	t.Helper()
	planetest.Must(t, at.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job})
	at.Queued(t, job)
}

func (at waysPlane) pushes(job, commit string) {
	at.forge.SetCommit(planetest.Repository, commit, nil)
	at.forge.SetBranch(planetest.Repository, "tsune/"+job, commit)
}

func (at waysPlane) forgets(t *testing.T) {
	t.Helper()
	if _, err := databasetest.SQL(at.Stores.Database).ExecContext(t.Context(), `DELETE FROM run_checkpoints`); err != nil {
		t.Fatal(err)
	}
}

func TestTheTextAndTheCommandsNameTheSameWayOnARealControlPlane(t *testing.T) {
	host := forgetest.New()
	p := planetest.Start(t, planetest.Options{Factory: pipelineOfSteps(oneGate), Forges: host.Forges()})
	at := waysPlane{p, p.NewRunner(t, "runner-1"), host}
	const waiting, failed, held, queued = "a waiting job", "a failed job", "a held push", "a run in the queue"
	const newCommits, nothingSaved = "new commits on the branch", "nothing saved"

	for _, test := range []struct {
		job, change, pipeline string
		// answers says that the gate takes an approval, or the push an allowance.
		answers bool
		// from is the step that keeps the change, and empty for a job that starts again.
		from string
	}{
		{waiting, "no change", oneGate, true, ""},
		{waiting, "a new gate", "checkout spec new? g1? build publish", false, "new"},
		{waiting, "a new plain step", "checkout scan spec g1? build publish", false, "scan"},
		{waiting, "a renamed step", "checkout spec g1b? build publish", false, "g1b"},
		{waiting, "a step that is gone", "checkout g1? build publish", false, "g1"},
		{waiting, "a pipeline that is gone", noPipeline, false, ""},
		{waiting, newCommits, oneGate, true, ""},
		{waiting, nothingSaved, oneGate, false, ""},

		{failed, "no change", oneGate, false, "build"},
		{failed, "a new gate", "checkout spec new? g1? build publish", false, "new"},
		{failed, "a new plain step", "checkout scan spec g1? build publish", false, "scan"},
		{failed, "a new plain step after the gate", "checkout spec g1? lint build publish", false, "lint"},
		{failed, "a renamed step", "checkout spec g1? compile publish", false, "compile"},
		{failed, "a step that is gone", "checkout spec g1? publish", false, "publish"},
		{failed, "a pipeline that is gone", noPipeline, false, ""},
		{failed, newCommits, oneGate, false, "g1"},
		{failed, nothingSaved, oneGate, false, ""},

		{held, "no change", oneGate, true, "publish"},
		{held, "a new gate", "checkout spec g1? new? build publish", false, "new"},
		{held, "a new plain step", "checkout scan spec g1? build publish", false, "scan"},
		{held, "a new plain step after the gate", "checkout spec g1? lint build publish", true, "lint"},
		{held, "a renamed step", "checkout spec g1? build ship", false, "ship"},
		{held, "a step that is gone", "checkout spec g1? build", false, "build"},
		{held, "a pipeline that is gone", noPipeline, false, ""},
		{held, newCommits, oneGate, false, "g1"},
		{held, nothingSaved, oneGate, false, ""},

		{queued, "a new gate", "checkout spec new? g1? build publish", false, "new"},
		{queued, "a new plain step", "checkout scan spec g1? build publish", false, "scan"},
		{queued, "a renamed step", "checkout spec g1b? build publish", false, "g1b"},
		{queued, "a step that is gone", "checkout g1? build publish", false, "g1"},
		{queued, "a pipeline that is gone", noPipeline, false, ""},
		{queued, newCommits, oneGate, false, "g1"},
		{queued, newCommits + " and a new gate", "checkout spec new? g1? build publish", false, "new"},
	} {
		t.Run(test.job+"/"+test.change, func(t *testing.T) {
			job := at.StartJob(t, planetest.NewJob(test.job+test.change)).Id
			at.pushes(job, judgedCommit)
			at.ends(t, job, runs.Waiting, "g1", nil)
			now := at.with(t, test.pipeline)
			switch test.job {
			case failed:
				at.approves(t, job)
				at.ends(t, job, runs.Failed, "build", nil)
			case held:
				at.approves(t, job)
				at.ends(t, job, runs.Failed, "publish", &runnerv1.PushHeld{Findings: []string{"changes protected path go.mod"}})
			case queued:
				at.approves(t, job)
			}
			if strings.HasPrefix(test.change, newCommits) {
				at.pushes(job, nextCommit)
			}
			if test.change == nothingSaved {
				at.forgets(t)
			}
			refused := test.job == queued
			if test.change == newCommits && (test.job == failed || test.job == held) {
				page := at.Job(t, job)
				planetest.Must(t, at.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: page.RerunFrom, AllowHeldPush: test.job == held, RunId: page.Job.HeldPush.GetRunId()})
				at.Queued(t, job)
				refused = true
			}
			if refused {
				runner := *at.runner
				if run := now.RunnerWith(runner.Name, runner.Token).Ask(t, 0); run != nil {
					t.Fatalf("a runner gets %+v, want no run", run)
				}
				at.WaitForState(t, job, stateFailed)
			}

			page := now.Job(t, job)
			says := func(args ...string) string {
				got := runWithInput(t, unreadInput{t}, append(append([]string{"job"}, args...), "--url", now.URL, "--token", now.Operator.Token)...)
				return got.stdout + got.stderr
			}
			shown := says("show", job)
			t.Logf("tsune job show:\n%s", shown)

			if test.job == waiting {
				refusal := page.Job.Gate.ApprovalRefused
				if (refusal == "") != test.answers || page.Job.Gate.SendBackTo != test.from || strings.Contains(shown, "send-back") != (test.from != "") {
					t.Errorf("the gate refuses an approval with %q and goes back to %q, want an answer: %t, and %q", refusal, page.Job.Gate.SendBackTo, test.answers, test.from)
				}
				requireStep(t, "the text of the page", stepOfAText, refusal, test.from)
				if !test.answers {
					requireSays(t, says("approve", job, "--yes"), refusal[1:])
				}
				if test.change == newCommits {
					requireSays(t, says("approve", job, "--yes"), "tsune/"+job)
				}
				planetest.Must(t, at.Operator.Jobs.CancelJob, &tsunev1.CancelJobRequest{JobId: job})
				return
			}

			if page.RerunFrom != test.from || test.from != "" && !slices.Contains(page.RerunSteps, test.from) {
				t.Errorf("the job runs again from %q of %q, want %q", page.RerunFrom, page.RerunSteps, test.from)
			}
			requireStep(t, "show", stepOfACommand, shown, test.from)
			if start := "tsune job rerun " + job + " --url"; !strings.Contains(shown, start) {
				t.Errorf("show has no command for a run from the start")
			}
			if test.change != nothingSaved && test.pipeline != noPipeline {
				_, err := planetest.Call(t, now.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: fromTheText})
				requireStep(t, "the server", stepOfAText, err.Error(), test.from)
			}
			if refused {
				requireStep(t, "the text of the run", stepOfAText, shown, test.from)
			}
			if test.job == held {
				if strings.Contains(shown, "--allow-held-push") != test.answers {
					t.Errorf("show offers an allowance: %t, want %t", !test.answers, test.answers)
				}
				if !test.answers && !refused {
					requireStep(t, "the refused allowance", stepOfACommand, says("rerun", job, "--allow-held-push", "--yes"), test.from)
				}
			}
			if test.pipeline != noPipeline {
				planetest.Must(t, now.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job, FromStep: page.RerunFrom})
				planetest.Must(t, at.Operator.Jobs.CancelJob, &tsunev1.CancelJobRequest{JobId: job})
			}
		})
	}
}

func requireStep(t *testing.T, who string, named *regexp.Regexp, text, want string) {
	t.Helper()
	got := ""
	if found := named.FindStringSubmatch(text); found != nil {
		got = found[1]
	}
	if got != want {
		t.Errorf("%s names step %q, want %q, in:\n%s", who, got, want, text)
	}
}
