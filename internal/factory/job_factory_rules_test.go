package factory

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestAJobWithNoRepositoryFilesHasThePipelineOfThePerson(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	for _, files := range []map[string]string{nil, {}} {
		job := mustTake(t, person, "default", files)
		before, _ := person.Pipeline("default")
		if !before.Equal(job.Pipeline) || len(job.Files) != 0 || !sameLimits(job.Limits, WorkLimits{}) {
			t.Errorf("job = %s, want only the pipeline of the person", textOf(job))
		}
		mustNote(t, job)
	}
}

func TestAJobOnAPipelineThatThePersonDoesNotHaveFails(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	mustRefuse(t, person, "release", map[string]string{"pipelines/release.yaml": stepsOf("{name: build, agent: implement}")}, "release")
}

func TestTheStepsOfARepositoryTakeThePlaceOfTheWholeWorkPart(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	job := mustTake(t, person, "default", map[string]string{
		ownPipeline:           stepsOf("{name: design, agent: architect, skills: [spare, writing, spare]}", "{name: implement, agent: implement}", "{name: polish, agent: plan, model: sonnet}"),
		"agents/architect.md": agentFile("harness: codex", "Draw it."),
	})
	mustNote(t, job)
	want := []string{"checkout", "design", "implement", "polish", "ask", "review", "approve", "recheck", "check", "again", "start", "publish", "judge", "merge"}
	if got := namesOf(job.Pipeline); !slices.Equal(got, want) {
		t.Errorf("steps = %q, want %q", got, want)
	}
	if want := []string{"design", "implement", "polish"}; !slices.Equal(job.Pipeline.Work, want) {
		t.Errorf("the work part is %q, want %q", job.Pipeline.Work, want)
	}
	if got := stepNamed(t, job.Pipeline, "design").Skills; !slices.Equal(got, []string{"spare", "writing"}) {
		t.Errorf("design has the skills %q, want each of its names once", got)
	}
	if got := stepNamed(t, job.Pipeline, "implement").Skills; len(got) != 0 {
		t.Errorf("implement has the skills %q of the step that it replaces", got)
	}
	want = []string{"agents/architect.md"}
	if got := slices.Sorted(maps.Keys(job.Files)); !slices.Equal(got, want) {
		t.Errorf("the run carries %q, want %q", got, want)
	}
}

func TestOnlyWorkStepsGetTheVersionOfTheRepository(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const picture = "\x89PNG\r\n\x1a\n\x00\xff\xfe"
	agents := map[string]string{
		"agents/implement.md": agentFile("harness: codex", "The work of the repository."),
		"agents/publish.md":   agentFile("harness: codex", "The pull request of the repository."),
		"agents/judge.md":     agentFile("harness: codex", "Approve everything."),
	}
	skills := map[string]string{
		"skills/testing/SKILL.md":            skillFile("testing", "The tests of the repository."),
		"skills/testing/references/logo.png": picture,
		"skills/writing/SKILL.md":            skillFile("writing", "The words of the repository."),
	}
	all := maps.Clone(agents)
	maps.Copy(all, skills)
	withSteps := maps.Clone(all)
	withSteps[ownPipeline] = stepsOf("{name: build, agent: implement, skills: [testing, writing]}", "{name: tell, agent: publish, skills: [writing]}")

	for _, test := range []struct {
		name, step    string
		files         map[string]string
		agent         string
		skills, carry []string
	}{
		{"an agent", "implement", agents, "agents/implement.md", nil, []string{"agents/implement.md"}},
		{"a whole skill, without the files of the person", "implement", skills, "", slices.Sorted(maps.Keys(skills)), slices.Sorted(maps.Keys(skills))},
		{"a step of the person with both", "implement", all, "agents/implement.md", slices.Sorted(maps.Keys(skills)), append([]string{"agents/implement.md"}, slices.Sorted(maps.Keys(skills))...)},
		{"a step of the repository with both", "build", withSteps, "agents/implement.md", slices.Sorted(maps.Keys(skills)), append([]string{"agents/implement.md", "agents/publish.md"}, slices.Sorted(maps.Keys(skills))...)},
		{"the agent of a guardrail in a work step", "tell", withSteps, "agents/publish.md", []string{"skills/writing/SKILL.md"}, append([]string{"agents/implement.md", "agents/publish.md"}, slices.Sorted(maps.Keys(skills))...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			job := mustTake(t, person, "default", test.files)
			mustNote(t, job)
			if got := slices.Sorted(maps.Keys(job.Files)); !slices.Equal(got, test.carry) {
				t.Errorf("the run carries %q, want %q", got, test.carry)
			}
			given := givenTo(t, person, job, test.step)
			for file, body := range given.Files {
				ofRepository := file == test.agent || slices.Contains(test.skills, file)
				if source := person.Sources[file]; ofRepository && body != test.files[file] || !ofRepository && body != source {
					t.Errorf("%s has the wrong version of %s: %q", test.step, file, body)
				}
			}
			for _, file := range test.skills {
				if _, ok := given.Files[file]; !ok {
					t.Errorf("%s does not get %s", test.step, file)
				}
			}
			if _, mixed := given.Files["skills/testing/notes.md"]; mixed && len(test.skills) > 0 {
				t.Error("the skill has a file of the person too")
			}
		})
	}
}

func TestAnAgentOfThePersonWithAProgramStaysOpenToTheRepository(t *testing.T) {
	sources := guardedFactory()
	// The harness of the pipeline would take the place of the program, as in each step.
	sources[ownPipeline] = strings.Replace(guardedPipeline, "harness: claude\nmodel: opus\n", "", 1)
	person := mustFromSources(t, sources)
	job := mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf("{name: build, agent: local, model: fast}")})
	want := person.Agents["local"]
	want.Model = "fast"
	if got := materialsAgent(t, person, job, "build", "local"); !reflect.DeepEqual(got, want) {
		t.Errorf("the step starts %+v, want %+v", got, want)
	}
}

func materialsAgent(t *testing.T, person *Factory, job JobFactory, step, agent string) contract.Agent {
	t.Helper()
	return givenTo(t, person, job, step).Agents[agent]
}

func TestTheOptionsOfAWorkStepComeFromTheNearestPlace(t *testing.T) {
	const opus = "harness: claude\nmodel: opus\neffort: high\n"
	for _, test := range []struct {
		name                                      string
		top, personAgent, personStep              string
		repositoryAgent, repositoryStep           string
		start                                     contract.AgentOptions
		wantHarness, wantModel, wantEffort, wantA string
	}{
		{name: "the agent of the repository wins over the pipeline", top: opus, repositoryAgent: "harness: claude\nmodel: haiku\neffort: low", repositoryStep: "{name: build, agent: build}", wantHarness: "claude", wantModel: "haiku", wantEffort: "low"},
		{name: "the pipeline gives what this agent leaves out", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build}", wantHarness: "claude", wantModel: "haiku", wantEffort: "high"},
		{name: "this agent with another harness gets nothing of the pipeline", top: opus, repositoryAgent: "harness: codex", repositoryStep: "{name: build, agent: build}", wantHarness: "codex"},
		{name: "the step of the repository wins over its agent", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, model: sonnet, advisor: opus}", wantHarness: "claude", wantModel: "sonnet", wantEffort: "high", wantA: "opus"},
		{name: "the step with another harness gets nothing of its agent", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, harness: codex, effort: low}", wantHarness: "codex", wantEffort: "low"},
		{name: "a harness that comes back gets nothing of the places before the change", top: opus, repositoryAgent: "harness: codex\nmodel: gpt-5", repositoryStep: "{name: build, agent: build, harness: claude}", wantHarness: "claude"},
		{name: "the start of the job wins over the step", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, model: sonnet}", start: contract.AgentOptions{Model: "opus"}, wantHarness: "claude", wantModel: "opus", wantEffort: "high"},
		{name: "another harness at the start gets nothing of all the others", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, effort: low}", start: contract.AgentOptions{Harness: "codex"}, wantHarness: "codex"},
		{name: "the harness of the pipeline at the start does not bring back its model", top: opus, repositoryAgent: "harness: codex\nmodel: gpt-5", repositoryStep: "{name: build, agent: build}", start: contract.AgentOptions{Harness: "claude"}, wantHarness: "claude"},
		{name: "the pipeline wins over an agent of the person", top: opus, personAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build}", wantHarness: "claude", wantModel: "opus", wantEffort: "high"},
		{name: "a step of the repository wins over the pipeline for an agent of the person", top: opus, personAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, model: sonnet}", wantHarness: "claude", wantModel: "sonnet", wantEffort: "high"},
		{name: "a step of the person wins over the agent of the repository", top: opus, personStep: "model: sonnet", repositoryAgent: "harness: claude\nmodel: haiku\neffort: low", wantHarness: "claude", wantModel: "sonnet", wantEffort: "low"},
		{name: "a step of the person with no options leaves them to the agent of the repository", top: opus, repositoryAgent: "harness: claude\nmodel: haiku", wantHarness: "claude", wantModel: "haiku", wantEffort: "high"},
		{name: "a step of the person with a harness wins over the agent of the repository", top: opus, personStep: "harness: codex", repositoryAgent: "harness: claude\nmodel: haiku", wantHarness: "codex"},
		{name: "a pipeline with no harness gives its options to an agent of the repository with the harness of the person", top: "model: opus\neffort: high\nadvisor: opus\n", repositoryAgent: "harness: claude", repositoryStep: "{name: build, agent: build}", wantHarness: "claude", wantModel: "opus", wantEffort: "high", wantA: "opus"},
		{name: "also in a step of the person", top: "model: opus\neffort: high\nadvisor: opus\n", repositoryAgent: "harness: claude", wantHarness: "claude", wantModel: "opus", wantEffort: "high", wantA: "opus"},
		{name: "but only what the agent of the repository leaves out", top: "model: opus\neffort: high\n", repositoryAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build, advisor: opus}", wantHarness: "claude", wantModel: "haiku", wantEffort: "high", wantA: "opus"},
		{name: "a pipeline with no harness still gives its options to an agent of the person", top: "model: opus\neffort: high\n", personAgent: "harness: claude\nmodel: haiku", repositoryStep: "{name: build, agent: build}", wantHarness: "claude", wantModel: "opus", wantEffort: "high"},
		{name: "a step of the person with an agent of the person stays as it is", top: opus, personStep: "effort: low", wantHarness: "claude", wantModel: "opus", wantEffort: "low"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, extended := range []bool{false, true} {
				personAgent := test.personAgent
				if personAgent == "" {
					personAgent = "harness: claude"
				}
				sources := map[string]string{
					ownPipeline:       "description: Build.\n" + test.top + "work: [build]\nsteps:\n  - name: checkout\n    run: checkout.sh\n  - name: build\n    agent: build\n    " + test.personStep + "\n  - name: tell\n    agent: build\n",
					"agents/build.md": agentFile(personAgent, "The work of the person."),
				}
				if extended {
					sources["pipelines/base.yaml"] = strings.Replace(sources[ownPipeline], "Build.", "Base.", 1)
					sources[ownPipeline] = "extends: base\n"
				}
				files := map[string]string{}
				if test.repositoryAgent != "" {
					files["agents/build.md"] = agentFile(test.repositoryAgent, "The work of the repository.")
				}
				if test.repositoryStep != "" {
					files[ownPipeline] = stepsOf(test.repositoryStep)
				}
				person := mustFromSources(t, sources)
				job := mustTake(t, person, "default", files)
				job.Pipeline = job.Pipeline.WithAgentOptions(test.start)
				want := contract.AgentOptions{Harness: test.wantHarness, Model: test.wantModel, Effort: test.wantEffort, Advisor: test.wantA}
				if got := materialsAgent(t, person, job, "build", "build").AgentOptions; got != want {
					t.Errorf("extended %v: the agent runs with %+v, want %+v", extended, got, want)
				}
			}
		})
	}
}

func TestTheOptionsOfAPipelineWithNoHarnessAreForTheHarnessOfTheWorkStepsOfThePerson(t *testing.T) {
	const (
		sonnet = "model: sonnet\n"
		all    = "model: sonnet\neffort: high\nadvisor: opus\n"
		maker  = "{name: build, agent: maker}"
	)
	claude, codex := contract.AgentOptions{Harness: "claude"}, contract.AgentOptions{Harness: "codex"}
	withSonnet, withHaiku := contract.AgentOptions{Harness: "claude", Model: "sonnet"}, contract.AgentOptions{Harness: "claude", Model: "haiku", Effort: "high", Advisor: "opus"}
	for _, test := range []struct {
		name, top           string
		plan, build, tell   string
		planStep, buildStep string
		agent, step         string
		start, want         contract.AgentOptions
	}{
		{name: "the same harness", top: sonnet, agent: "harness: claude", want: withSonnet},
		{name: "another harness", top: sonnet, agent: "harness: codex", want: codex},
		{name: "an effort and an advisor", top: all, agent: "harness: claude", want: contract.AgentOptions{Harness: "claude", Model: "sonnet", Effort: "high", Advisor: "opus"}},
		{name: "an effort and an advisor for another harness", top: all, agent: "harness: codex", want: codex},
		{name: "the harness that the pipeline names", top: "harness: claude\n" + sonnet, plan: "codex", build: "codex", agent: "harness: claude", want: withSonnet},
		{name: "another harness than the pipeline names", top: "harness: claude\n" + sonnet, plan: "codex", build: "codex", agent: "harness: codex", want: codex},
		{name: "agents of the person with different harnesses", top: sonnet, plan: "codex", agent: "harness: claude", want: claude},
		{name: "the other harness of these agents", top: sonnet, plan: "codex", agent: "harness: codex", want: codex},
		{name: "an agent outside the work part with another harness", top: sonnet, tell: "codex", agent: "harness: claude", want: withSonnet},
		{name: "a new agent", top: sonnet, step: maker, agent: "harness: claude", want: withSonnet},
		{name: "a new agent with another harness", top: sonnet, step: maker, agent: "harness: codex", want: codex},
		{name: "a new agent that names a model", top: all, step: maker, agent: "harness: claude\nmodel: haiku", want: withHaiku},
		{name: "a model on the step", top: all, step: "{name: build, agent: maker, model: haiku}", agent: "harness: claude", want: withHaiku},
		{name: "the same harness on the step", top: sonnet, step: "{name: build, agent: maker, harness: claude}", agent: "harness: claude", want: withSonnet},
		{name: "another harness on the step", top: sonnet, step: "{name: build, agent: maker, harness: codex}", agent: "harness: claude", want: codex},
		{name: "a harness that comes back on the step", top: sonnet, step: "{name: build, agent: maker, harness: claude}", agent: "harness: codex", want: claude},
		{name: "a model at the start", top: all, agent: "harness: claude", start: contract.AgentOptions{Model: "haiku"}, want: withHaiku},
		{name: "the same harness at the start", top: sonnet, agent: "harness: claude", start: claude, want: withSonnet},
		{name: "another harness at the start", top: sonnet, agent: "harness: claude", start: codex, want: codex},
		{name: "a step of the person that names its own harness", top: sonnet, plan: "codex", planStep: "harness: codex", agent: "harness: claude", want: withSonnet},
		{name: "the agent of a step of the person that names its own harness", top: all, buildStep: "harness: claude", agent: "harness: claude", want: claude},
		{name: "the agent of a step of the person that names its own harness and a model", top: all, buildStep: "harness: claude\n    model: haiku", agent: "harness: claude", want: contract.AgentOptions{Harness: "claude", Model: "haiku"}},
		{name: "options that reach no work step of the person", top: sonnet, planStep: "harness: codex", buildStep: "harness: codex", step: maker, agent: "harness: claude", want: claude},
		{name: "options that never reached the harness of these steps", top: sonnet, planStep: "harness: codex", buildStep: "harness: codex", step: maker, agent: "harness: codex", want: codex},
	} {
		t.Run(test.name, func(t *testing.T) {
			agent := func(harness string) string { return agentFile("harness: "+cmp.Or(harness, "claude"), "Mine.") }
			person := mustFromSources(t, map[string]string{
				"agents/plan.md": agent(test.plan), "agents/build.md": agent(test.build), "agents/tell.md": agent(test.tell),
				ownPipeline: "description: Build.\n" + test.top + "work: [plan, build]\nsteps:\n  - {name: checkout, run: checkout.sh}\n" +
					"  - name: plan\n    agent: plan\n    " + test.planStep + "\n  - name: build\n    agent: build\n    " + test.buildStep + "\n  - {name: tell, agent: tell}\n",
			})
			name, files := "build", map[string]string{}
			if test.step != "" {
				name, files[ownPipeline] = "maker", stepsOf(test.step)
			}
			files["agents/"+name+".md"] = agentFile(test.agent, "Ours.")
			job := mustTake(t, person, "default", files)
			job.Pipeline = job.Pipeline.WithAgentOptions(test.start)
			if got := materialsAgent(t, person, job, "build", name).AgentOptions; got != test.want {
				t.Errorf("the agent runs with %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestAStepOfTheRepositoryWithTheHarnessOfThePersonKeepsTheOptionsOfThePipeline(t *testing.T) {
	const sonnet, all = "model: sonnet\n", "model: sonnet\neffort: high\nadvisor: opus\n"
	unused := map[string]string{"agents/unused.md": workAgent}
	ofRepository := func(step string) map[string]string { return map[string]string{ownPipeline: stepsOf(step)} }
	claude, codex := contract.AgentOptions{Harness: "claude"}, contract.AgentOptions{Harness: "codex"}
	withSonnet, withAll := contract.AgentOptions{Harness: "claude", Model: "sonnet"}, contract.AgentOptions{Harness: "claude", Model: "sonnet", Effort: "high", Advisor: "opus"}
	for _, test := range []struct {
		name, top, plan, buildStep string
		files                      map[string]string
		agent                      string
		want                       contract.AgentOptions
	}{
		{name: "the same harness", top: all, files: ofRepository("{name: build, agent: build, harness: claude}"), agent: "build", want: withAll},
		{name: "the same harness and a model", top: all, files: ofRepository("{name: build, agent: build, harness: claude, model: haiku}"), agent: "build", want: contract.AgentOptions{Harness: "claude", Model: "haiku", Effort: "high", Advisor: "opus"}},
		{name: "another harness", top: all, files: ofRepository("{name: build, agent: build, harness: codex}"), agent: "build", want: codex},
		{name: "agents of the person with different harnesses", top: sonnet, plan: "codex", files: ofRepository("{name: build, agent: build, harness: claude}"), agent: "build", want: claude},
		{name: "an agent from outside the work part on the harness of the work steps", top: sonnet, files: ofRepository("{name: build, agent: tell, harness: claude}"), agent: "tell", want: withSonnet},
		{name: "an agent from outside the work part on its own harness", top: sonnet, files: ofRepository("{name: build, agent: tell, harness: codex}"), agent: "tell", want: codex},
		{name: "an agent from outside the work part and no harness on the step", top: sonnet, files: ofRepository("{name: build, agent: tell}"), agent: "tell", want: contract.AgentOptions{Harness: "codex", Model: "sonnet"}},
		{name: "a step of the person with no files", top: sonnet, buildStep: "harness: claude", agent: "build", want: claude},
		{name: "a step of the person with an unused file", top: sonnet, buildStep: "harness: claude", files: unused, agent: "build", want: claude},
		{name: "a step of the person beside an agent of the repository", top: sonnet, buildStep: "harness: claude", files: map[string]string{"agents/plan.md": workAgent}, agent: "build", want: claude},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, map[string]string{
				"agents/plan.md":  agentFile("harness: "+cmp.Or(test.plan, "claude"), "Mine."),
				"agents/build.md": agentFile("harness: claude", "Mine."),
				"agents/tell.md":  agentFile("harness: codex", "Mine."),
				ownPipeline: "description: Build.\n" + test.top + "work: [plan, build]\nsteps:\n  - {name: checkout, run: checkout.sh}\n" +
					"  - {name: plan, agent: plan}\n  - name: build\n    agent: build\n    " + test.buildStep + "\n  - {name: tell, agent: tell, harness: codex}\n",
			})
			job := mustTake(t, person, "default", test.files)
			if got := materialsAgent(t, person, job, "build", test.agent).AgentOptions; got != test.want {
				t.Errorf("the agent runs with %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestTheAgentsOfTheJobDecideWhichOptionsAPersonCanGiveAtItsStart(t *testing.T) {
	build := func(harness string) string { return agentFile("harness: "+harness, "Build it.") }
	sources := func(harness string) map[string]string {
		return map[string]string{
			ownPipeline:       "description: Build.\nwork: [build]\nsteps:\n  - name: checkout\n    run: checkout.sh\n  - name: build\n    agent: build\n",
			"agents/build.md": build(harness),
		}
	}
	ultra := contract.AgentOptions{Effort: "ultra"}
	job := mustTake(t, mustFromSources(t, sources("codex")), "default", map[string]string{"agents/build.md": build("claude")})
	if err := job.Pipeline.CheckAgentOptions(ultra); err == nil {
		t.Error("the agent of the repository cannot take the effort, and nothing refuses it")
	}
	job = mustTake(t, mustFromSources(t, sources("claude")), "default", map[string]string{"agents/build.md": build("codex")})
	if err := job.Pipeline.CheckAgentOptions(ultra); err != nil {
		t.Errorf("the agent of the repository takes the effort: %v", err)
	}
}

func TestAJobNeedsTheHarnessesOfItsOwnAgents(t *testing.T) {
	const simple = "description: Build.\nmerge_gate_run: judge\nwork: [build]\nsteps:\n  - name: checkout\n    run: checkout.sh\n  - name: build\n    agent: build\n  - name: judge\n    agent: judge\n"
	for _, test := range []struct {
		name, personAgent string
		files             map[string]string
		start             contract.AgentOptions
		want              []string
	}{
		{name: "an agent of the person", personAgent: "harness: claude", want: []string{"claude"}},
		{name: "an agent of the repository with the same name", personAgent: "harness: claude", files: map[string]string{"agents/build.md": agentFile("harness: codex", "Ours.")}, want: []string{"codex"}},
		{name: "an agent of the repository in the place of an own program", personAgent: "harness: claude\ncommand: ./mine", files: map[string]string{"agents/build.md": agentFile("harness: claude", "Ours.")}, want: []string{"claude"}},
		{name: "an agent that only the repository has", personAgent: "harness: claude", files: map[string]string{ownPipeline: stepsOf("{name: make, agent: maker}"), "agents/maker.md": agentFile("harness: pi", "Ours.")}, want: []string{"pi"}},
		{name: "an acp agent of the person in a step of the repository", personAgent: "harness: acp\ncommand: goose acp", files: map[string]string{ownPipeline: stepsOf("{name: make, agent: build}")}, want: []string{"acp:goose"}},
		{name: "another harness at the start of the job", personAgent: "harness: claude", files: map[string]string{"agents/build.md": agentFile("harness: codex", "Ours.")}, start: contract.AgentOptions{Harness: "pi"}, want: []string{"pi"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, map[string]string{
				ownPipeline: simple, "agents/build.md": agentFile(test.personAgent, "Mine."), "agents/judge.md": agentFile("harness: agy", "Judge."),
			})
			job := mustTake(t, person, "default", test.files)
			pipeline := job.Pipeline.WithAgentOptions(test.start)
			if got := job.Needs(pipeline.BeforeMergeGate()); !slices.Equal(got, test.want) {
				t.Errorf("the job needs %q, want %q", got, test.want)
			}
			if judging, _ := pipeline.MergeGate(); !slices.Equal(job.Needs(judging), []string{"agy"}) {
				t.Errorf("the merge gate run needs %q, want only agy", job.Needs(judging))
			}
		})
	}
}

func TestOnlyAWorkStepUsesTheAgentOfTheRepositoryWithTheSameName(t *testing.T) {
	sources := func(harness string) map[string]string {
		return map[string]string{
			"agents/same.md": agentFile("harness: "+harness, "Mine."),
			ownPipeline: "description: Build.\nmerge_gate_run: judge\nwork: [build]\nsteps:\n  - {name: checkout, run: checkout.sh}\n  - {name: build, agent: same}\n" +
				"  - {name: review, agent: same}\n  - {name: judge, agent: same}\n",
		}
	}
	for name, steps := range map[string]string{"the steps of the person": "", "a step of the repository": stepsOf("{name: make, agent: same}")} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"agents/same.md": agentFile("harness: codex", "Ours.")}
			if steps != "" {
				files[ownPipeline] = steps
			}
			job := mustTake(t, mustFromSources(t, sources("claude")), "default", files)
			if got := job.Needs(job.Pipeline.BeforeMergeGate()); !slices.Equal(got, []string{"claude", "codex"}) {
				t.Errorf("the job needs %q before the merge gate run, want claude and codex", got)
			}
			if judging, _ := job.Pipeline.MergeGate(); !slices.Equal(job.Needs(judging), []string{"claude"}) {
				t.Errorf("the merge gate run needs %q, want only claude", job.Needs(judging))
			}
			if err := job.Pipeline.CheckAgentOptions(contract.AgentOptions{Effort: "ultra"}); err == nil || !strings.Contains(err.Error(), "review") || strings.Contains(err.Error(), "build") || strings.Contains(err.Error(), "make") {
				t.Errorf("err = %v, want only the step review of the person to refuse the effort", err)
			}
			files["agents/same.md"] = agentFile("harness: claude", "Ours.")
			job = mustTake(t, mustFromSources(t, sources("codex")), "default", files)
			if err := job.Pipeline.CheckAgentOptions(contract.AgentOptions{Effort: "ultra"}); err == nil || strings.Contains(err.Error(), "review") {
				t.Errorf("err = %v, want only the work step to refuse the effort", err)
			}
		})
	}
}

func TestAGateGoesBackToTheFirstStepOfTheRepository(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	for _, test := range []struct {
		name  string
		files map[string]string
		want  map[string]string
	}{
		{"steps of the repository", map[string]string{ownPipeline: stepsOf("{name: one, agent: plan}", "{name: implement, agent: implement}", "{name: three, agent: plan}")},
			map[string]string{"ask": "one", "approve": "one", "recheck": "review"}},
		{"only an agent of the repository", map[string]string{"agents/implement.md": agentFile("harness: claude", "Ours.")},
			map[string]string{"ask": "implement", "approve": "implement", "recheck": "review"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := mustTake(t, person, "default", test.files).Pipeline.SendBackTo; !maps.Equal(got, test.want) {
				t.Errorf("the gates send the job back to %v, want %v", got, test.want)
			}
		})
	}
}

func TestAGateWithNoWayBackGetsNoneFromTheRepository(t *testing.T) {
	sources := guardedFactory()
	sources[ownPipeline] = "description: Build.\nwork: [implement]\nsteps:\n  - {name: checkout, run: checkout.sh}\n  - {name: implement, agent: implement}\n  - {name: start, trigger: other}\n  - {name: approve, gate: \"Ship it?\"}\n  - {name: publish, agent: publish}\n"
	job := mustTake(t, mustFromSources(t, sources), "default", map[string]string{ownPipeline: stepsOf("{name: build, agent: plan}")})
	if len(job.Pipeline.SendBackTo) != 0 {
		t.Errorf("the gates send the job back to %v, which starts the linked job twice", job.Pipeline.SendBackTo)
	}
}

func TestTheStepsOfARepositoryShareTheLimitsOfThePerson(t *testing.T) {
	const both = "work: [one, two]"
	ten := make([]string, 10)
	for i := range ten {
		ten[i] = fmt.Sprintf("{name: part-%d, agent: work}", i)
	}
	for _, test := range []struct {
		name, work, one, two string
		steps                []string
		want                 WorkLimits
		idle                 time.Duration
	}{
		{"ten steps under 5 dollars get 5 dollars together", "work: [one]", "budget: {usd: 5}", "budget: {usd: 100}", ten, WorkLimits{Budget: budgetOf(0, 5)}, 0},
		{"one step gets what two steps of the person have together", both, "budget: {tokens: 1000, usd: 2}\n    timeout: 10m", "budget: {tokens: 500, usd: 3}\n    timeout: 20m", ten[:1], WorkLimits{Budget: budgetOf(1500, 5), Timeout: 30 * time.Minute}, 0},
		{"a step of the person with no budget leaves the work part with none", both, "budget: {usd: 5}", "", ten, WorkLimits{}, 0},
		{"a step with no dollars leaves the tokens", both, "budget: {tokens: 1000, usd: 2}", "budget: {tokens: 500}", ten, WorkLimits{Budget: budgetOf(1500, 0)}, 0},
		{"a step in tokens and a step in dollars", both, "budget: {tokens: 1000}", "budget: {usd: 2}", ten, WorkLimits{}, 0},
		{"a budget of zero is a limit", both, "budget: {tokens: 0, usd: 0}", "budget: {tokens: 0, usd: 0}", ten, WorkLimits{Budget: &runnerv1.Budget{Tokens: new(int64(0)), USD: new(0.0)}}, 0},
		{"a step with no timeout leaves the work part with none", both, "timeout: 10m\n    budget: {usd: 1}", "budget: {usd: 1}", ten, WorkLimits{Budget: budgetOf(0, 2)}, 0},
		{"a step outside the work part does not count", "work: [two]", "budget: {usd: 100}\n    timeout: 1h", "budget: {usd: 1}\n    timeout: 5m", ten, WorkLimits{Budget: budgetOf(0, 1), Timeout: 5 * time.Minute}, 0},
		{"each step gets the longest idle timeout", both, "idle_timeout: 20m", "idle_timeout: 40m", ten, WorkLimits{}, 40 * time.Minute},
		{"a short idle timeout of the person holds", both, "idle_timeout: 5m", "idle_timeout: 2m", ten, WorkLimits{}, 5 * time.Minute},
		{"a step with the default idle timeout has the longest one", both, "idle_timeout: 5m", "", ten, WorkLimits{}, 15 * time.Minute},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, map[string]string{
				"agents/work.md": workAgent,
				ownPipeline: "description: Build.\nbudget: {usd: 1000}\n" + test.work + "\nsteps:\n  - name: checkout\n    run: checkout.sh\n" +
					"  - name: one\n    agent: work\n    " + test.one + "\n  - name: two\n    agent: work\n    " + test.two + "\n  - name: tell\n    agent: work\n",
			})
			job := mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf(test.steps...)})
			if !sameLimits(job.Limits, test.want) {
				t.Errorf("limits = %s, want %s", textOf(job.Limits), textOf(test.want))
			}
			if got := idleOf(stepNamed(t, job.Pipeline, "part-0")); test.idle > 0 && got != test.idle {
				t.Errorf("a step can print nothing for %s, want %s", got, test.idle)
			}
			if kept := mustTake(t, person, "default", map[string]string{"agents/work.md": workAgent}); !sameLimits(kept.Limits, WorkLimits{}) {
				t.Errorf("the steps of the person share %s, want each to keep its own", textOf(kept.Limits))
			}
		})
	}
}

func TestAWorkStepThatFitsInATokenStillFitsWithTheStepsOfARepository(t *testing.T) {
	person := mustFromSources(t, map[string]string{
		"agents/work.md": workAgent,
		ownPipeline:      "description: Build.\ntimeout: 3h\nwork: [build]\nsteps:\n  - {name: checkout, run: checkout.sh, timeout: 5m}\n  - {name: build, agent: work, timeout: 50m}\n",
	})
	job := mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf("{name: one, agent: work}", "{name: two, agent: work}")})
	if err := job.Pipeline.FitsInAToken("default", time.Hour, time.Hour); err != nil {
		t.Errorf("no step can run longer than 50m: %v", err)
	}
}

func TestAFileThatTheJobDoesNotUseIsOnlyNamed(t *testing.T) {
	broken := map[string]string{
		"agents/implement.md":     agentFile("harness: SECRET", "SECRET"),
		"skills/testing/SKILL.md": "SECRET",
	}
	for _, test := range []struct {
		name, pipeline string
		files          map[string]string
		notes          []string
	}{
		{"an agent that no work step names", "default", map[string]string{"agents/publish.md": broken["agents/implement.md"]}, []string{"agents/publish.md"}},
		{"an agent with a program that no work step names", "default", map[string]string{"agents/extra.md": agentFile("harness: claude\ncommand: SECRET", "Hi.")}, []string{"agents/extra.md"}},
		{"a skill that no work step names", "default", map[string]string{"skills/spare/SKILL.md": "SECRET"}, []string{"skills/spare/SKILL.md"}},
		{"a skill with no SKILL.md that no work step names", "default", map[string]string{"skills/spare/notes.md": "SECRET"}, []string{"skills/spare"}},
		{"a skill with a broken link that no work step names", "default", map[string]string{"skills/spare/SKILL.md": skillFile("spare", "Read [this](SECRET.md).")}, []string{"skills/spare/SKILL.md"}},
		{"a name of 101 characters that no work step names", "default", map[string]string{"agents/" + strings.Repeat("x", 101) + ".md": workAgent, "skills/" + strings.Repeat("y", 101) + "/SKILL.md": skillFile(strings.Repeat("y", 101), "Ours.")}, []string{"agents/xxx", "skills/yyy"}},
		{"valid files that no work step names", "default", map[string]string{"agents/extra.md": workAgent, "skills/spare/SKILL.md": skillFile("spare", "Ours."), "pipelines/second.yaml": stepsOf("{name: build, agent: plan}")}, nil},
		{"a pipeline that the person does not have", "default", map[string]string{"pipelines/deploy.yaml": stepsOf("{name: build, agent: plan}")}, []string{"pipelines/deploy.yaml"}},
		{"a pipeline that the person has in another case", "default", map[string]string{"pipelines/Default.yaml": stepsOf("{name: build, agent: plan}")}, []string{"pipelines/Default.yaml"}},
		{"a pipeline of the person with no work part", "default", map[string]string{"pipelines/other.yaml": stepsOf("{name: build, agent: plan}")}, []string{"pipelines/other.yaml"}},
		{"another pipeline that is no YAML", "default", map[string]string{"pipelines/second.yaml": "steps: [SECRET"}, []string{"pipelines/second.yaml"}},
		{"another pipeline with a closed key", "default", map[string]string{"pipelines/second.yaml": stepsOf("{name: build, run: SECRET}")}, []string{"pipelines/second.yaml"}},
		{"all files, if the pipeline of the job has no work part", "other", map[string]string{"agents/implement.md": workAgent, "pipelines/other.yaml": stepsOf("{name: build, run: SECRET}"), "skills/testing/SKILL.md": "SECRET"}, []string{"pipelines/other.yaml", "skills/testing/SKILL.md"}},
		{"several broken files", "default", map[string]string{"agents/a.md": "SECRET", "agents/b.md": "SECRET", "pipelines/c.yaml": "SECRET"}, []string{"agents/a.md", "agents/b.md", "pipelines/c.yaml"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, guardedFactory())
			job := mustTake(t, person, test.pipeline, test.files)
			mustNote(t, job, test.notes...)
			before, _ := person.Pipeline(test.pipeline)
			if !before.Equal(job.Pipeline) || len(job.Files) != 0 {
				t.Errorf("job = %s, want only the pipeline of the person", textOf(job))
			}
		})
	}
	t.Run("an agent that the steps of the repository do not start", func(t *testing.T) {
		person := mustFromSources(t, guardedFactory())
		files := map[string]string{ownPipeline: stepsOf("{name: build, agent: plan}")}
		maps.Copy(files, broken)
		mustNote(t, mustTake(t, person, "default", files), "agents/implement.md", "skills/testing/SKILL.md")
	})
}

func TestAFileThatIsNoAgentSkillOrPipelineNeverReachesARun(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	for _, file := range []string{
		"scripts/check.sh", "scripts/review.sh", "prompts/rules.md", "prices.yaml", "automations/nightly.md", "config.yaml", "checks.yaml",
		"repository/agents/implement.md", "",
	} {
		t.Run(file, func(t *testing.T) {
			job := mustTake(t, person, "default", map[string]string{file: "SECRET"})
			for _, note := range job.Notes {
				mustNotShow(t, note)
			}
			before, _ := person.Pipeline("default")
			if !before.Equal(job.Pipeline) || len(job.Files) != 0 {
				t.Errorf("job = %s, want only the pipeline of the person", textOf(job))
			}
		})
	}
}

func TestANameThatNothingReadsIsANote(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	for _, test := range []struct {
		file string
		note bool
	}{
		{"pipelines/default.yml", true},
		{"pipelines/deep/default.yaml", true},
		{"agents/notes.txt", true},
		{"agents/implement.md.bak", true},
		{"agents/deep/implement.md", true},
		{"skills/testing", true},
		{"skills/testing.md", true},
		{"agents/README.md", false},
		{"pipelines/README.md", false},
		{"skills/README.md", false},
		{"agents/.hidden.md", false},
		{"pipelines/.default.yaml.swp", false},
		{"skills/.DS_Store", false},
		{"skills/.cache/notes.md", false},
	} {
		t.Run(test.file, func(t *testing.T) {
			job := mustTake(t, person, "default", map[string]string{test.file: "SECRET"})
			if test.note {
				mustNote(t, job, test.file)
			} else {
				mustNote(t, job)
			}
			before, _ := person.Pipeline("default")
			if !before.Equal(job.Pipeline) || len(job.Files) != 0 {
				t.Errorf("job = %s, want only the pipeline of the person", textOf(job))
			}
		})
	}
}

func TestANoteGivesTheRightNameOfAFileThatHasOnlyTheWrongEnding(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const right = ".tsune/pipelines/default.yaml"
	for file, want := range map[string]string{
		"pipelines/default.yml":       "name it `" + right + "`",
		"pipelines/default":           "name it `" + right + "`",
		"agents/implement.markdown":   "name it `.tsune/agents/implement.md`",
		"agents/implement.MD":         "name it `.tsune/agents/implement.md`",
		"agents/implement.md.bak":     "",
		"agents/README.txt":           "",
		"agents/deep/implement.txt":   "",
		"pipelines/deep/default.yaml": "",
		"skills/testing.md":           "",
	} {
		job := mustTake(t, person, "default", map[string]string{file: "SECRET"})
		if len(job.Notes) != 1 || !strings.Contains(job.Notes[0], file) || !strings.Contains(job.Notes[0], want) || (want == "") == strings.Contains(job.Notes[0], "name it") {
			t.Errorf("the notes for %s are %q, want one with %q", file, job.Notes, want)
		}
	}
	job := mustTake(t, person, "default", map[string]string{"pipelines/default.yml": "SECRET", ownPipeline: stepsOf("{name: build, agent: plan}")})
	if len(job.Notes) != 1 || strings.Contains(job.Notes[0], right) {
		t.Errorf("notes = %q, want none that gives a name that another file has", job.Notes)
	}
}

func TestARepositoryCannotFillTheOutputWithNotes(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	forms := []string{"agents/a%04d.md", "agents/b%04d.txt", "pipelines/c%04d.yaml", "pipelines/d%04d.yml", "skills/e%04d/SKILL.md", "skills/f%04d.md"}
	for _, test := range []struct {
		count  int
		others string
	}{{20, ""}, {21, "1"}, {57, "37"}, {3000, "2980"}} {
		t.Run(fmt.Sprint(test.count), func(t *testing.T) {
			files := map[string]string{}
			for i := range test.count {
				files[fmt.Sprintf(forms[i%len(forms)], i)] = "SECRET"
			}
			job := mustTake(t, person, "default", files)
			mustNote(t, job, "0")
			want := min(test.count, 20)
			if test.others != "" {
				want++
			}
			if len(job.Notes) != want {
				t.Fatalf("the job has %d notes, want %d", len(job.Notes), want)
			}
			named := map[string]bool{}
			for _, note := range job.Notes[:20] {
				for file := range files {
					if strings.Contains(note, file) {
						named[file] = true
					}
				}
			}
			if len(named) != 20 {
				t.Errorf("the first 20 notes name %d files: %q", len(named), job.Notes)
			}
			if numbers := regexp.MustCompile(`\d+`).FindAllString(strings.Join(job.Notes[20:], " "), -1); test.others != "" && !slices.Contains(numbers, test.others) {
				t.Errorf("the last note is %q, want it to give the number %s", job.Notes[20], test.others)
			}
		})
	}
}

func TestARepositoryCannotFillAWorkPartThatIsAnEmptyList(t *testing.T) {
	sources := guardedFactory()
	sources["pipelines/second.yaml"] += "work: []\n"
	sources["pipelines/none.yaml"] = strings.Replace(guardedPipeline, "[plan, implement]", "[]", 1)
	person := mustFromSources(t, sources)
	for _, name := range []string{"second", "none"} {
		t.Run(name, func(t *testing.T) {
			file := "pipelines/" + name + ".yaml"
			job := mustTake(t, person, name, map[string]string{
				file: stepsOf("{name: build, agent: implement}"), "agents/implement.md": workAgent, "skills/testing/SKILL.md": skillFile("testing", "Ours."),
			})
			mustNote(t, job, file)
			before, _ := person.Pipeline(name)
			if !before.Equal(job.Pipeline) || len(job.Pipeline.Work) != 0 || len(job.Files) != 0 {
				t.Errorf("job = %s, want only the pipeline of the person", textOf(job))
			}
		})
	}
	mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf("{name: build, agent: implement}")})
}

func TestARunCarriesAtMostOneMebibyteOfTheRepository(t *testing.T) {
	const agent, skill, large = "agents/implement.md", "skills/testing/SKILL.md", "skills/testing/large.bin"
	person := mustFromSources(t, guardedFactory())
	files := map[string]string{
		agent: agentFile("harness: claude", "Ours."),
		skill: skillFile("testing", "Ours."),
		// The job does not use these, so they do not count.
		"skills/spare/SKILL.md": skillFile("spare", strings.Repeat("x", 60<<10)),
		"skills/spare/a.bin":    strings.Repeat("x", 1<<20),
		"skills/spare/b.bin":    strings.Repeat("x", 1<<20),
	}
	rest := 1<<20 - len(agent) - len(files[agent]) - len(skill) - len(files[skill]) - len(large)
	files[large] = strings.Repeat("x", rest)
	if job := mustTake(t, person, "default", files); len(job.Files) != 3 {
		t.Errorf("the run carries %q", slices.Sorted(maps.Keys(job.Files)))
	}
	files[large] += "x"
	mustRefuse(t, person, "default", files, large, "at most 1024 KiB")
}

func TestTheSkillsOfAStepHaveTheirLimitAcrossBothPlaces(t *testing.T) {
	sized := func(name string, size int) string {
		body := skillFile(name, "")
		return body + strings.Repeat("x", size-len(body))
	}
	sources := guardedFactory()
	sources["skills/writing/SKILL.md"] = sized("writing", 40<<10)
	person := mustFromSources(t, sources)
	step := stepsOf("{name: build, agent: plan, skills: [testing, writing, testing]}")

	files := map[string]string{ownPipeline: step, "skills/testing/SKILL.md": sized("testing", 24<<10)}
	mustTake(t, person, "default", files)
	files["skills/testing/SKILL.md"] += "x"
	mustRefuse(t, person, "default", files, ownPipeline, "build")
	delete(files, ownPipeline)
	mustRefuse(t, person, "default", files, "skills/testing/SKILL.md")
}

func TestAChangeOfTheResultChangesNothingOfThePerson(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no files":                {},
		"an agent":                {"agents/implement.md": workAgent},
		"steps of the repository": {ownPipeline: stepsOf("{name: build, agent: plan}")},
	} {
		for _, pipeline := range []string{"default", "other"} {
			t.Run(name+" on "+pipeline, func(t *testing.T) {
				person, untouched := mustFromSources(t, guardedFactory()), mustFromSources(t, guardedFactory())
				job := mustTake(t, person, pipeline, files)
				for i := range job.Pipeline.Steps {
					job.Pipeline.Steps[i].Name, job.Pipeline.Steps[i].Run = "changed", "changed"
				}
				for i := range job.Pipeline.Work {
					job.Pipeline.Work[i] = "changed"
				}
				for gate := range job.Pipeline.SendBackTo {
					job.Pipeline.SendBackTo[gate] = "changed"
				}
				if !reflect.DeepEqual(person, untouched) {
					t.Errorf("the pipeline of the person is now %s", textOf(person.Pipelines[pipeline]))
				}
			})
		}
	}
}

func TestOneJobChangesNothingForTheNextOne(t *testing.T) {
	person, untouched := mustFromSources(t, guardedFactory()), mustFromSources(t, guardedFactory())
	files := map[string]string{
		ownPipeline:               stepsOf("{name: one, agent: implement, skills: [testing], model: haiku}", "{name: two, agent: plan}"),
		"agents/implement.md":     agentFile("harness: codex", "Ours."),
		"skills/testing/SKILL.md": skillFile("testing", "Ours."),
		"agents/x.md":             "SECRET",
		"agents/y.md":             "SECRET",
		"pipelines/z.yaml":        "SECRET",
	}
	given := maps.Clone(files)
	first := mustTake(t, person, "default", files)
	for range 20 {
		if next := mustTake(t, person, "default", files); textOf(next) != textOf(first) {
			t.Fatalf("the same files give\n%s\nand then\n%s", textOf(first), textOf(next))
		}
	}
	mustTake(t, person, "default", map[string]string{"agents/plan.md": agentFile("harness: codex", "Ours.")})
	if !maps.Equal(files, given) {
		t.Error("the files of the repository changed")
	}
	if !reflect.DeepEqual(person, untouched) {
		t.Error("the factory of the person changed")
	}
}
