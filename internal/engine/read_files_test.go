package engine_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	eventsv1 "github.com/LeonBerner/tsune/api/events/v1"
	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	firstCommit  = "1111111111111111111111111111111111111111"
	secondCommit = "2222222222222222222222222222222222222222"
	callsOfARead = 4
)

// filesNamed gives a repository whose files in all three folders say name, and whose pipeline has one step with it.
func filesNamed(name string) map[string]string {
	return map[string]string{
		repositoryPipeline:         repositorySteps("{name: " + name + ", agent: implement, skills: [testing]}"),
		"agents/implement.md":      agentText("codex", "The work of "+name+"."),
		"skills/testing/SKILL.md":  skillText("The tests of " + name + "."),
		"skills/testing/logo.data": "\x89\xff\x00" + name,
	}
}

func stepsNamed(name string) string { return "checkout " + name + " approve publish" }

// pushes puts files into .tsune/ on the default branch.
func pushes(fake *forgetest.Forge, repo, commit string, files map[string]string) {
	onMain(fake, repo, commit, inTsune(files))
}

func inTsune(files map[string]string) map[string]string {
	inside := map[string]string{"README.md": "The project."}
	for name, body := range files {
		inside[".tsune/"+name] = body
	}
	return inside
}

func forgeEngine(t *testing.T, pipeline string) (*engine.Engine, *forgetest.Forge) {
	t.Helper()
	e := personEngine(t, pipeline)
	return e, fakeForge(e)
}

func keptFiles(t *testing.T, e *engine.Engine, job record.Job) map[string]string {
	t.Helper()
	hash := reloaded(t, e, job).RepositoryFiles
	if hash == "" {
		t.Fatalf("the job holds no files: %s", lastMessage(t, e, job.ID))
	}
	files, err := e.Snapshots.RepositoryFiles(t.Context(), hash)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func readsLogged(t *testing.T, e *engine.Engine, job record.Job) []string {
	t.Helper()
	logged, err := storeOf(e).Events(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for _, each := range logged {
		if each.Type == eventsv1.RepoFilesRead {
			reads = append(reads, string(each.Body))
		}
	}
	return reads
}

func requireWorkOf(t *testing.T, request *runnerv1.RunRequest, name string) {
	t.Helper()
	files := filesNamed(name)
	delete(files, repositoryPipeline)
	if got := filesOfWork(request.RepositoryWork); stepList(request) != stepsNamed(name) || !maps.Equal(got, files) {
		t.Errorf("the run has %s with the files %q, want %s with %q", stepList(request), got, stepsNamed(name), files)
	}
}

func TestANewJobTakesTheFilesOfTheDefaultBranch(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	files := filesNamed("compile")
	inside := inTsune(files)
	inside[".tsune/setup.yaml"], inside[".tsune/prompts/rules.md"] = "run: make\n", "The rules of the repository."
	inside["agents/implement.md"] = agentText("agy", "An agent outside .tsune/.")
	fake.SetAccess("owner/repo", forge.Access{DefaultBranch: "trunk"})
	fake.SetCommit("owner/repo", firstCommit, inside)
	fake.SetBranch("owner/repo", "trunk", firstCommit)
	fake.SetCommit("owner/repo", secondCommit, inTsune(filesNamed("other")))
	fake.SetBranch("owner/repo", "main", secondCommit)
	fake.SetTag("owner/repo", "trunk", secondCommit)
	job := newJob(t, e, record.NewJob{})

	requireWorkOf(t, startsAt(t, e, ""), "compile")
	if got := keptFiles(t, e, job); !maps.Equal(got, files) {
		t.Errorf("the job keeps %q, want %q", got, files)
	}
	if logged := readsLogged(t, e, job); len(logged) != 1 || !strings.Contains(logged[0], firstCommit) {
		t.Errorf("the log has the reads %q, want one of %s", logged, firstCommit)
	}

	reads := fake.RepositoryReads()
	if len(reads) != callsOfARead || reads[0].Call != "Access" || reads[1].Ref != "refs/heads/trunk" || reads[2].Ref != firstCommit || reads[3].Ref != firstCommit {
		t.Fatalf("the reads are %+v, want the branch once, and then its commit", reads)
	}
	paths := []string{reads[1].Path, reads[2].Path, reads[3].Path}
	if slices.Sort(paths); !slices.Equal(paths, []string{".tsune/agents", ".tsune/pipelines", ".tsune/skills"}) {
		t.Errorf("the reads are of %q", paths)
	}
}

func TestAllFilesOfAJobAreOfOneCommit(t *testing.T) {
	for after, want := range map[int]string{1: "second", 2: "first", 3: "first", 4: "first"} {
		e, fake := forgeEngine(t, workPipeline)
		pushes(fake, "owner/repo", firstCommit, filesNamed("first"))
		calls := 0
		fake.OnRead = func(context.Context, forgetest.RepositoryRead) error {
			if calls++; calls == after+1 {
				pushes(fake, "owner/repo", secondCommit, filesNamed("second"))
			}
			return nil
		}
		job := newJob(t, e, record.NewJob{})
		queueRuns(t, e)
		if got := keptFiles(t, e, job); !maps.Equal(got, filesNamed(want)) {
			t.Errorf("a push after %d calls: the job keeps %q, want the files of the %s commit", after, got, want)
		}
	}
}

func TestAJobWhoseRepositoryHasNoFilesReadsOnce(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	job := newJob(t, e, record.NewJob{})
	run := startsAt(t, e, "")
	if got := keptFiles(t, e, job); len(got) != 0 {
		t.Errorf("the job keeps %q, want no file", got)
	}
	if got := stepList(run); got != stepsOfThePerson || run.RepositoryWork != nil || run.Notes != nil {
		t.Errorf("the run has %s, the work %+v and the notes %q, want only what the person gave", got, run.RepositoryWork, run.Notes)
	}
	pushes(fake, "owner/repo", firstCommit, filesNamed("late"))
	loseRunner(t, e, run)
	later(e, time.Hour)
	if got := stepList(startsAt(t, e, "")); got != stepsOfThePerson {
		t.Errorf("the retry has %s, want %s", got, stepsOfThePerson)
	}
	if reads := fake.RepositoryReads(); len(reads) != callsOfARead {
		t.Errorf("%d reads %+v, want %d", len(reads), reads, callsOfARead)
	}
}

func TestAJobWithNoForgeOrNoSnapshotsRunsWithThePipelineOfThePerson(t *testing.T) {
	for name, lose := range map[string]func(*engine.Engine){
		"no forge":     func(e *engine.Engine) { setForges(e, nil) },
		"no snapshots": func(e *engine.Engine) { e.Snapshots = nil },
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
			lose(e)
			job := newJob(t, e, record.NewJob{})
			queueRuns(t, e)
			if got := listOf(queuedRun(t, e, job.ID).Steps); got != "checkout plan implement approve? publish" {
				t.Errorf("the run keeps the steps %s, want those of the person", got)
			}
			if got := reloaded(t, e, job); got.RepositoryFiles != "" || len(fake.RepositoryReads()) != 0 {
				t.Errorf("the job holds %q after the reads %+v, want none", got.RepositoryFiles, fake.RepositoryReads())
			}
		})
	}
}

// turn is a job that took the files "first". The branch then got "second", and goOn leads to the next run.
type turn struct {
	pipeline string
	begin    func(*testing.T, *engine.Engine) record.Job
	goOn     func(*testing.T, *engine.Engine, record.Job) record.Job
	files    string
	from     string
}

func TestWhichFilesEachRunOfAJobHas(t *testing.T) {
	reply := orchestrator.Reply{By: "alice", Comments: []jobs.Comment{{Body: "Add a test."}}}
	send := func(signals ...orchestrator.Signal) func(*testing.T, *engine.Engine, record.Job) record.Job {
		return func(t *testing.T, e *engine.Engine, job record.Job) record.Job {
			for _, each := range signals {
				signal(t, e, job, each)
			}
			return job
		}
	}
	begins := func(reach func(*testing.T, *engine.Engine, *runnerv1.RunRequest)) func(*testing.T, *engine.Engine) record.Job {
		return func(t *testing.T, e *engine.Engine) record.Job {
			job := newJob(t, e, record.NewJob{SourceKey: "first"})
			reach(t, e, startsAt(t, e, ""))
			return job
		}
	}
	runs := begins(func(*testing.T, *engine.Engine, *runnerv1.RunRequest) {})
	atGate := begins(func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { waitsAt(t, e, run, "approve") })
	failed := begins(func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) {
		failsAt(t, e, run, "first")
		failsAt(t, e, assignRun(t, e), "first")
	})
	another := func(change func(*record.NewJob, record.Job)) func(*testing.T, *engine.Engine, record.Job) record.Job {
		return func(t *testing.T, e *engine.Engine, first record.Job) record.Job {
			request := record.NewJob{SourceKey: "second"}
			change(&request, first)
			return newJob(t, e, request)
		}
	}
	replay := func(t *testing.T, e *engine.Engine, first record.Job) record.Job {
		candidate, err := e.Candidate(personWith(workPipeline))
		if err != nil {
			t.Fatal(err)
		}
		return newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "eval", Snapshot: candidate.Snapshot, BaseSHA: evalBase, ReplayOf: first.ID, Trial: 1})
	}
	endsRun := func(t *testing.T, e *engine.Engine, job record.Job) {
		complete(t, e, latestRun(t, e, job), succeed(runnerv1.OutcomeNoChange, "Nothing to change."))
	}
	noGate := strings.Replace(workPipeline, approveStep, "", 1)

	for name, row := range map[string]turn{
		"a new job":    {workPipeline, runs, another(func(*record.NewJob, record.Job) {}), "second", ""},
		"a linked job": {workPipeline, runs, another(func(r *record.NewJob, first record.Job) { r.ParentJobID = first.ID }), "second", ""},
		"a fork":       {workPipeline, runs, another(func(r *record.NewJob, first record.Job) { r.ForkOf, r.BaseSHA = first.ID, evalBase }), "second", ""},

		"a run again from the first step": {workPipeline, failed, send(orchestrator.Rerun{By: "alice"}), "second", ""},
		"a reply to a job that ended":     {workPipeline, failed, send(reply), "second", ""},
		"a reply during the last run": {noGate, runs, func(t *testing.T, e *engine.Engine, job record.Job) record.Job {
			signal(t, e, job, reply)
			endsRun(t, e, job)
			return job
		}, "second", ""},

		"a reply at a gate": {workPipeline, atGate, send(reply, orchestrator.ApproveGate{By: "alice"}), "first", "publish"},
		"a reply during a run that another one follows": {workPipeline, runs, func(t *testing.T, e *engine.Engine, job record.Job) record.Job {
			signal(t, e, job, reply)
			waitsAt(t, e, &runnerv1.RunRequest{RunID: latestRun(t, e, job)}, "approve")
			approve(t, e, job)
			return job
		}, "first", "publish"},
		"an approval":               {workPipeline, atGate, send(orchestrator.ApproveGate{By: "alice"}), "first", "publish"},
		"a send back":               {workPipeline, atGate, send(orchestrator.SendBackGate{By: "alice", Message: "Again."}), "first", "first"},
		"a run again from its step": {workPipeline, failed, send(orchestrator.Rerun{By: "alice", FromStep: "first"}), "first", "first"},
		"a retry":                   {workPipeline, begins(func(t *testing.T, e *engine.Engine, run *runnerv1.RunRequest) { loseRunner(t, e, run) }), send(), "first", ""},
		"an eval of a job":          {workPipeline, failed, replay, "first", ""},
		"an eval of an unread job": {workPipeline, func(t *testing.T, e *engine.Engine) record.Job {
			job := newJob(t, e, record.NewJob{SourceKey: "first"})
			if _, err := e.Store.Cancel(t.Context(), job.ID, "alice"); err != nil {
				t.Fatal(err)
			}
			return job
		}, replay, "second", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := forgeEngine(t, row.pipeline)
			pushes(fake, "owner/repo", firstCommit, filesNamed("first"))
			first := row.begin(t, e)
			pushes(fake, "owner/repo", secondCommit, filesNamed("second"))
			before := len(fake.RepositoryReads())
			later(e, time.Minute)
			job := row.goOn(t, e, first)

			later(e, time.Minute)
			queueRuns(t, e)
			run := assignedTo(t, e, job)
			if run.ResumeFromStep != row.from {
				t.Errorf("the run starts at %q, want %q", run.ResumeFromStep, row.from)
			}
			if got := keptFiles(t, e, job); !maps.Equal(got, filesNamed(row.files)) {
				t.Errorf("the job keeps %q, want the files of the %s commit", got, row.files)
			}
			if want := strings.Replace(stepsNamed(row.files), " approve", map[bool]string{true: "", false: " approve"}[row.pipeline == noGate], 1); stepList(run) != want {
				t.Errorf("the run has %s, want %s", stepList(run), want)
			}
			calls := 0
			if row.files == "second" {
				calls = callsOfARead
			}
			if reads := fake.RepositoryReads()[before:]; len(reads) != calls {
				t.Errorf("%d calls of the forge %+v, want %d", len(reads), reads, calls)
			}
		})
	}
}

func latestRun(t *testing.T, e *engine.Engine, job record.Job) string {
	t.Helper()
	history, err := storeOf(e).RunsOf(t.Context(), job.ID)
	if err != nil || len(history) == 0 {
		t.Fatalf("runs = %+v, %v, want at least one", history, err)
	}
	return history[len(history)-1].ID
}

func assignedTo(t *testing.T, e *engine.Engine, job record.Job) *runnerv1.RunRequest {
	t.Helper()
	for run := assign(t, e); run != nil; run = assign(t, e) {
		if run.JobID == job.ID {
			return run
		}
	}
	t.Fatalf("no run of the job starts: %s", lastMessage(t, e, job.ID))
	return nil
}

func TestWhichFilesARunForAPullRequestHas(t *testing.T) {
	comment := func(login, body string) func(*reviewed) {
		return func(r *reviewed) {
			r.says(login, body)
			r.passes(2 * time.Minute)
		}
	}
	for name, row := range map[string]struct {
		asks  func(*reviewed)
		files string
	}{
		"a person asks for a fix":       {comment("ana", "/tsune fix"), "second"},
		"a person asks for a retry":     {comment("ana", "/tsune retry"), "second"},
		"a person comments":             {comment("ana", "Rename this."), "second"},
		"PR Steward acts on a check":    {func(r *reviewed) { r.pull.Checks = []forge.Check{{Name: "test", State: forge.CheckFail}} }, "first"},
		"PR Steward acts on a bot":      {comment("lint[bot]", "A finding."), "first"},
		"PR Steward acts on a conflict": {func(r *reviewed) { r.pull.PR.MergeState = forge.MergeConflicting }, "first"},
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := forgeEngine(t, strings.Replace(workPipeline, approveStep, "", 1))
			setStewardRetries(e, 2)
			pushes(fake, "owner/repo", firstCommit, filesNamed("first"))
			r := reviewedOn(t, e)
			pushes(fake, "owner/repo", secondCommit, filesNamed("second"))
			before := len(fake.RepositoryReads())
			row.asks(r)
			r.looks(jobs.Working)

			run := assignRun(t, e)
			if got, want := stepList(run), "checkout "+row.files+" publish"; got != want {
				t.Errorf("the run has %s, want %s", got, want)
			}
			calls := 0
			if row.files == "second" {
				calls = callsOfARead
			}
			if reads := fake.RepositoryReads()[before:]; len(reads) != calls {
				t.Errorf("%d calls of the forge %+v, want %d", len(reads), reads, calls)
			}
			kept := reloaded(t, e, r.job).RepositoryFiles
			judge := handOver(t, e, run, succeed(runnerv1.OutcomeNoChange, "Fixed."))
			if judge.RepositoryWork != nil || reloaded(t, e, r.job).RepositoryFiles != kept || len(fake.RepositoryReads()) != before+calls {
				t.Errorf("the merge gate run has the work %+v and the reads %+v, want no file and no read", judge.RepositoryWork, fake.RepositoryReads()[before:])
			}
		})
	}
}

func TestNotesOfTheRepositoryAreForTheRunsButNotForTheMergeGateRun(t *testing.T) {
	e, fake := forgeEngine(t, strings.Replace(workPipeline, approveStep, "", 1))
	pushes(fake, "owner/repo", firstCommit, map[string]string{
		"pipelines/unknown.yaml": repositorySteps("{name: a, agent: implement}"),
		"pipelines/other.yaml":   repositorySteps("{name: b, agent: implement}"),
	})
	judgedPull(e)
	job := newJob(t, e, record.NewJob{})
	run := startsAt(t, e, "")
	if run.RepositoryWork != nil || stepList(run) != "checkout plan implement publish" {
		t.Errorf("the run has %s with the work %+v, want only what the person gave", stepList(run), run.RepositoryWork)
	}
	notes := strings.Join(run.Notes, "\n")
	says(t, notes, "pipelines/unknown.yaml", "pipelines/other.yaml")
	if len(run.Notes) != 2 {
		t.Errorf("notes = %q, want one for each file", run.Notes)
	}
	if strings.Contains(run.Prompt, "unknown.yaml") || strings.Contains(strings.Join(messages(t, e, job.ID), "\n"), "unknown.yaml") {
		t.Errorf("the agent reads the note as a part of the request: %s", run.Prompt)
	}
	if judge := handOver(t, e, run, succeed(runnerv1.OutcomeNoChange, "Left open.")); len(judge.Notes) != 0 {
		t.Errorf("the merge gate run has the notes %q", judge.Notes)
	}
}

func TestTheRunOfAnEvalChecksItsOptionsAgainstTheJoinedPipeline(t *testing.T) {
	advised := contract.AgentOptions{Advisor: "opus"}
	for changed, fits := range map[string]bool{"agents/implement.md": true, "agents/plan.md": false} {
		t.Run(changed, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, map[string]string{"agents/implement.md": agentText("claude", "The work of the repository.")})
			original := newJob(t, e, record.NewJob{SourceKey: "replayed", AgentOptions: advised})
			startsAt(t, e, "")

			tried := personWith(workPipeline)
			tried[changed] = agentText("codex", "The candidate.")
			candidate, err := e.Candidate(tried)
			if err != nil {
				t.Fatal(err)
			}
			job := newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "eval", Snapshot: candidate.Snapshot, BaseSHA: evalBase, ReplayOf: original.ID, Trial: 1, AgentOptions: advised})
			if !fits {
				advance(t, e, job.ID)
				if got := state(t, e, job.ID); got != jobs.Failed {
					t.Fatalf("the eval is %s, want it failed", got)
				}
				says(t, lastMessage(t, e, job.ID), "step plan", "harness codex has no advisor setting")
				return
			}
			queueRuns(t, e)
			if got := assignedTo(t, e, job); got.RepositoryWork == nil {
				t.Errorf("the eval run has the steps %s, want the agent of the repository", stepList(got))
			}
		})
	}
}

func TestAnEvalGivesTheModelOfItsCandidateOnlyToTheHarnessOfTheCandidate(t *testing.T) {
	const ofRepository = "claude"
	for harness, want := range map[string]contract.AgentOptions{
		ofRepository: {Harness: ofRepository, Model: "sonnet"},
		"codex":      {Harness: ofRepository},
	} {
		t.Run(harness, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, map[string]string{"agents/implement.md": agentText(ofRepository, "The work of the repository.")})
			original := newJob(t, e, record.NewJob{SourceKey: "replayed"})
			startsAt(t, e, "")

			tried := personWith("model: sonnet\n" + workPipeline)
			tried["agents/plan.md"], tried["agents/implement.md"] = agentText(harness, "The plan of the candidate."), agentText(harness, "The work of the candidate.")
			candidate, err := e.Candidate(tried)
			if err != nil {
				t.Fatal(err)
			}
			job := newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "eval", Snapshot: candidate.Snapshot, BaseSHA: evalBase, ReplayOf: original.ID, Trial: 1})
			queueRuns(t, e)
			run := assignedTo(t, e, job)
			at := slices.IndexFunc(run.Steps, func(step runnerv1.Step) bool { return step.Name == "implement" })
			if at < 0 || run.Steps[at].AgentOptions != want {
				t.Errorf("the eval run has the steps %+v, want implement with %+v", run.Steps, want)
			}
		})
	}
}

func TestAnEvalWithOptionsThatDoNotFitNeverRuns(t *testing.T) {
	advised := contract.AgentOptions{Advisor: "opus"}
	e, fake := forgeEngine(t, workPipeline)
	pushes(fake, "owner/repo", firstCommit, map[string]string{})
	original := newJob(t, e, record.NewJob{SourceKey: "replayed", AgentOptions: advised})
	startsAt(t, e, "")

	tried := personWith(workPipeline)
	tried["agents/implement.md"] = agentText("codex", "The candidate.")
	candidate, err := e.Candidate(tried)
	if err != nil {
		t.Fatal(err)
	}
	job := newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "eval", Snapshot: candidate.Snapshot, BaseSHA: evalBase, ReplayOf: original.ID, Trial: 1, AgentOptions: advised})
	advance(t, e, job.ID)
	if got := state(t, e, job.ID); got != jobs.Failed {
		t.Fatalf("the eval is %s, want it failed before a run", got)
	}
	says(t, lastMessage(t, e, job.ID), "step implement", "harness codex has no advisor setting")
}
