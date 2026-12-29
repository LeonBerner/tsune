package controlplane_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/engine/enginetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/factory/live/livetest"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

func personFactory(t *testing.T, after string) *factory.Factory {
	t.Helper()
	loaded, err := factory.FromSources(map[string]string{
		"pipelines/default.yaml": `description: Build and publish.
work: [plan, implement]
steps:
  - {name: checkout, run: checkout.sh}
  - {name: plan, agent: planner}
  - {name: implement, agent: implementer}
  - {name: approve, gate: {message: "Ship it?", send_back_to: implement}}
` + after + `  - {name: publish, agent: publisher}
`,
		"agents/planner.md":     "---\nharness: claude\n---\nPlan.\n",
		"agents/implementer.md": "---\nharness: pi\n---\nWork.\n",
		"agents/publisher.md":   "---\nharness: claude\n---\nPublish.\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func repositoryWith(steps ...string) map[string]string {
	pipeline := "steps:\n"
	for _, step := range steps {
		pipeline += "  - {name: " + step + ", agent: builder}\n"
	}
	return map[string]string{"pipelines/default.yaml": pipeline, "agents/builder.md": "---\nharness: codex\nmodel: gpt-5\n---\nBuild.\n"}
}

// repositoryPlane has no leader, so a job gets the files of its repository before its first run.
type repositoryPlane struct {
	*planetest.Plane
	engine *engine.Engine
}

func newRepositoryPlane(t *testing.T) repositoryPlane {
	t.Helper()
	p := planetest.Start(t, planetest.Options{})
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	at := repositoryPlane{Plane: p}
	return at.with(t, personFactory(t, ""))
}

func (at repositoryPlane) with(t *testing.T, loaded *factory.Factory) repositoryPlane {
	t.Helper()
	stores := at.Stores
	return repositoryPlane{at.Beside(t, planetest.Options{Factory: loaded}), enginetest.New(t, engine.Options{
		Store: stores.Jobs, Snapshots: stores.Factory, Fleet: stores.Fleet, Live: livetest.New(live.Settings{Factory: loaded, RunTimeout: time.Hour, Handle: planetest.Handle}),
	})}
}

func (at repositoryPlane) queued(t *testing.T, request record.NewJob, files map[string]string) record.Job {
	t.Helper()
	request.Repo, request.Agent, request.Title, request.Body, request.Source, request.CreatedBy = planetest.Repository, "default", "Build it", "Build it.", "api", "alice"
	job, _, err := at.Stores.Jobs.CreateJob(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := at.Stores.Factory.ForRepository(files)
	if err != nil {
		t.Fatal(err)
	}
	if job, err = at.Stores.Jobs.KeepRepositoryFiles(t.Context(), job, snapshot, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := at.engine.Advance(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	return job
}

func (at repositoryPlane) assigned(t *testing.T) *runnerv1.RunRequest {
	t.Helper()
	request, err := at.engine.Assign(t.Context(), "runner-1", laptop("claude", "codex", "pi"))
	if err != nil || request == nil {
		t.Fatalf("request = %+v, %v, want a run", request, err)
	}
	return request
}

func shownSteps(page *tsunev1.GetJobResponse) string {
	var steps []string
	for _, step := range page.Steps {
		text := step.Name
		for _, agent := range step.Agents {
			text += ":" + agent.Name + "/" + agent.Options.GetHarness()
		}
		steps = append(steps, text)
	}
	return strings.Join(steps, " ")
}

const (
	shownOfTheRepository = "checkout draft:builder/codex build:builder/codex approve publish:publisher/claude"
	shownOfThePerson     = "checkout plan:planner/claude implement:implementer/pi approve publish:publisher/claude"
)

func TestEachPageShowsThePipelineThatTheRepositoryOfAJobFills(t *testing.T) {
	at := newRepositoryPlane(t)
	parent, _, err := at.Stores.Jobs.CreateJob(t.Context(), record.NewJob{Repo: planetest.Repository, Agent: "default", Source: "api", SourceKey: "parent", Title: "Parent", Body: "Plan.", CreatedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	job := at.queued(t, record.NewJob{SourceKey: "linked", ParentJobID: parent.ID}, repositoryWith("draft", "build"))
	runner := at.NewRunner(t, "runner-1")
	isOnline(t, runner, laptop("claude", "pi"))
	if got := waitsFor(t, at.Plane, job.ID).GetHarnesses(); !slices.Equal(got, []string{"codex"}) {
		t.Errorf("the page says that the job waits for %v, want codex", got)
	}

	run := at.assigned(t)
	page := at.Job(t, job.ID)
	if got := shownSteps(page); got != shownOfTheRepository {
		t.Errorf("the page shows %s, want %s", got, shownOfTheRepository)
	}
	var progress, linked []string
	for _, step := range page.Progress {
		progress = append(progress, step.Name)
	}
	for _, child := range at.Job(t, parent.ID).Children {
		for _, step := range child.Steps {
			linked = append(linked, step.Name)
		}
	}
	if want := []string{"checkout", "draft", "build", "approve", "publish"}; !slices.Equal(progress, want) || !slices.Equal(linked, want) {
		t.Errorf("the progress has %v, and that of the linked job under its parent %v, want %v", progress, linked, want)
	}

	for i, test := range []struct{ step, agent, harness, model string }{{"build", "builder", "codex", "gpt-5"}, {"publish", "publisher", "claude", ""}} {
		event := json.RawMessage(fmt.Sprintf(`{"sequence":%d,"time":"2026-10-01T10:00:00Z","type":"step.started","message":"name=%s"}`, i+1, test.step))
		if ack := runner.SendEvents(t, run.RunID, event); ack.Error != "" {
			t.Fatal(ack.Error)
		}
		working := theFleet(t, at.Plane).Runners[0].Jobs
		if len(working) != 1 || working[0].Step != test.step || len(working[0].Agents) != 1 {
			t.Fatalf("the fleet shows %v, want one agent at step %s", working, test.step)
		}
		if agent := working[0].Agents[0]; agent.Name != test.agent || agent.Options.GetHarness() != test.harness || agent.Options.GetModel() != test.model {
			t.Errorf("at step %s the fleet shows the agent %v, want %+v", test.step, agent, test)
		}
	}
}

func TestAPageShowsThePipelineOfThePersonWhenTheFilesDoNotFit(t *testing.T) {
	at := newRepositoryPlane(t)
	job := at.queued(t, record.NewJob{SourceKey: "gate"}, repositoryWith("draft", "build"))
	paused := runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve", Checkpoint: planetest.Saved("approve", "1111111", "")}
	if err := at.engine.Complete(t.Context(), at.assigned(t).RunID, paused); err != nil {
		t.Fatal(err)
	}
	if page := at.Job(t, job.ID); page.Job.Gate.ApprovalRefused != "" || page.Job.Gate.SendBackTo != "draft" {
		t.Errorf("gate = %v, want an approval to count and a send back to draft", page.Job.Gate)
	}

	page := at.with(t, personFactory(t, "  - {name: build, run: build.sh}\n")).Job(t, job.ID)
	if got, want := shownSteps(page), strings.Replace(shownOfThePerson, "approve ", "approve build ", 1); got != want {
		t.Errorf("the page shows %s, want the pipeline of the person %s", got, want)
	}
	if gate := page.Job.Gate; !strings.Contains(gate.ApprovalRefused, ".tsune/pipelines/default.yaml") || gate.SendBackTo != "" {
		t.Errorf("gate = %v, want a refusal that names the file of the repository", gate)
	}
}

func TestAPageSaysWhyARunWhoseFilesNobodyCanReadWaits(t *testing.T) {
	at := newRepositoryPlane(t)
	job := at.queued(t, record.NewJob{SourceKey: "unread"}, repositoryWith("draft"))
	isOnline(t, at.NewRunner(t, "runner-1"), laptop("claude", "codex", "pi"))
	if _, err := databasetest.SQL(at.Stores.Database).ExecContext(t.Context(), `ALTER TABLE factory_snapshots RENAME TO factory_snapshots_away`); err != nil {
		t.Fatal(err)
	}
	reasons := at.Job(t, job.ID).GetWait().GetReasons()
	if len(reasons) != 1 || reasons[0].Reason == nil {
		t.Errorf("the page gives the reasons %v, want one that the API names", reasons)
	}
}

func TestAPageSaysWhichForgeAJobWaitsForAndUntilWhen(t *testing.T) {
	at := newRepositoryPlane(t)
	job, _, err := at.Stores.Jobs.CreateJob(t.Context(), record.NewJob{Repo: planetest.Repository, Agent: "default", Source: "api", SourceKey: "silent", Title: "Draft it", Body: "Draft it.", CreatedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if err := at.Stores.Jobs.FilesUnanswered(t.Context(), job, "The forge did not answer."); err != nil {
		t.Fatal(err)
	}
	waits, err := at.Stores.Jobs.Job(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	reasons := at.Job(t, job.ID).GetWait().GetReasons()
	if len(reasons) != 1 || reasons[0].GetNoForgeAnswer().GetRepository() != job.Repo || !reasons[0].GetNoForgeAnswer().GetFailsAt().AsTime().Equal(*waits.FilesFailAt()) {
		t.Errorf("the page gives the reasons %v, want the forge of %s until %s", reasons, job.Repo, waits.FilesFailAt())
	}
}

func TestEachPageShowsTheStepsThatItsRunHas(t *testing.T) {
	at := newRepositoryPlane(t)
	r := rand.New(rand.NewPCG(7, 17))
	names := []string{"draft", "build", "polish", "plan", "implement", "review"}
	for _, after := range []string{"", "  - {name: check, run: check.sh}\n", "  - {name: second, gate: {message: \"Sure?\", send_back_to: plan}}\n"} {
		loaded := personFactory(t, after)
		now := at.with(t, loaded)
		for try := range 8 {
			var files map[string]string
			work := loaded.Pipelines["default"].Work
			if r.IntN(4) > 0 {
				shuffled := slices.Clone(names)
				r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
				work = shuffled[:1+r.IntN(4)]
				files = repositoryWith(work...)
			}
			job := now.queued(t, record.NewJob{SourceKey: fmt.Sprint(after, try)}, files)
			run := now.assigned(t)
			var has, shows []string
			for _, step := range run.Steps {
				has = append(has, step.Name)
			}
			for _, step := range now.Job(t, job.ID).Steps {
				shows = append(shows, step.Name)
			}
			var want []string
			for _, step := range loaded.Pipelines["default"].Steps {
				switch at := slices.Index(loaded.Pipelines["default"].Work, step.Name); {
				case at < 0:
					want = append(want, step.Name)
				case at == 0:
					want = append(want, work...)
				}
			}
			if !slices.Equal(has, want) || !slices.Equal(shows, want) {
				t.Fatalf("with the work %v the run has %v and the page shows %v, want %v", work, has, shows, want)
			}
			if err := now.engine.Complete(t.Context(), run.RunID, planetest.Succeeded("Done.")); err != nil {
				t.Fatal(err)
			}
		}
	}
}
