package engine_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

func TestARunnerIsGivenSeveralRunsAtOnceOldestFirst(t *testing.T) {
	e := newEngine(t)
	var want []string
	for i := range 6 {
		want = append(want, newJob(t, e, record.NewJob{SourceKey: fmt.Sprintf("key:%d", i)}).ID)
	}
	queueRuns(t, e)
	hello := runnerv1.Hello{Harnesses: []string{"steps"}}
	assign := func() []string {
		var got []string
		given, err := e.AssignMany(t.Context(), "runner-1", hello, 4, func(request *runnerv1.RunRequest) {
			if request.Pipeline != "default" || !runnerv1.ValidRunID(request.RunID) {
				t.Errorf("request = %+v", request)
			}
			got = append(got, request.JobID)
		})
		if err != nil || given != len(got) {
			t.Fatalf("gave %d, returned %d, err = %v", len(got), given, err)
		}
		// The runs arrive in any order.
		slices.Sort(got)
		return got
	}
	first, rest := assign(), assign()
	wantFirst, wantRest := slices.Sorted(slices.Values(want[:4])), slices.Sorted(slices.Values(want[4:]))
	if fmt.Sprint(first) != fmt.Sprint(wantFirst) || fmt.Sprint(rest) != fmt.Sprint(wantRest) {
		t.Fatalf("assigned %v then %v, want the four oldest %v then %v", first, rest, wantFirst, wantRest)
	}
}

func TestARefusedRunLeavesTheOthersClaimedWithIt(t *testing.T) {
	e := newEngine(t)
	forges := fakeForge(e).Forges()
	setForges(e, forge.Forges{forge.GitHubHost: forges[forge.GitHubHost], "codeberg.org": forgetest.New()})
	served := newJob(t, e, record.NewJob{SourceKey: "key:served"})
	unserved := newJob(t, e, record.NewJob{Repo: "codeberg.org/owner/repo", SourceKey: "key:codeberg"})
	queueRuns(t, e)
	setForges(e, forges)
	var assigned []string
	_, err := e.AssignMany(t.Context(), "runner-1", runnerv1.Hello{Harnesses: []string{"steps"}}, 5, func(request *runnerv1.RunRequest) {
		assigned = append(assigned, request.JobID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(assigned) != 1 || assigned[0] != served.ID {
		t.Fatalf("assigned %v, want only the run of %s", assigned, served.ID)
	}
	if message := lastMessage(t, e, unserved.ID); state(t, e, unserved.ID) != jobs.Failed || !strings.Contains(message, "cannot reach the repository") {
		t.Fatalf("the refused job is %s, %q", state(t, e, unserved.ID), message)
	}
}

func TestARunCarriesTheSkillsThatItsPipelineNamesAndAllAgents(t *testing.T) {
	shared := map[string]string{
		"agents/build.md":  "---\nharness: claude\n---\nBuild it.\n",
		"agents/spare.md":  "---\nharness: codex\n---\nNo step starts it.\n",
		"prompts/rules.md": "The rules.\n",
		"scripts/build.sh": "#!/bin/sh\ntsune agent build\n",
	}
	skills := map[string]map[string]string{}
	for _, name := range []string{"tests", "names", "spare"} {
		skills[name] = map[string]string{
			"skills/" + name + "/SKILL.md":             "---\nname: " + name + "\ndescription: How to do it.\n---\nSee [more](references/a/more.md).\n",
			"skills/" + name + "/references/a/more.md": "More on " + name + ".\n",
		}
	}
	sources := maps.Clone(shared)
	for _, files := range skills {
		maps.Copy(sources, files)
	}
	sources["pipelines/default.yaml"] = "description: Both.\nsteps:\n  - name: one\n    agent: build\n    skills: [tests]\n  - name: two\n    run: build.sh\n    skills: [names, tests]\n"
	sources["pipelines/other.yaml"] = "description: Another.\nsteps:\n  - name: one\n    agent: build\n    skills: [spare]\n"
	sources["pipelines/plain.yaml"] = "description: None.\nsteps:\n  - name: one\n    agent: build\n"
	e := newSnapshotEngine(t, loadSources(t, sources))

	for _, test := range []struct {
		pipeline string
		steps    [][]string
		carried  []string
	}{
		{"default", [][]string{{"tests"}, {"names", "tests"}}, []string{"tests", "names"}},
		{"other", [][]string{{"spare"}}, []string{"spare"}},
		{"plain", [][]string{nil}, nil},
	} {
		newJob(t, e, record.NewJob{Agent: test.pipeline, SourceKey: "key:" + test.pipeline})
		queueRuns(t, e)
		request, err := e.Assign(t.Context(), "runner-1", runnerv1.Hello{Harnesses: []string{"steps"}})
		if err != nil || request == nil || request.Pipeline != test.pipeline {
			t.Fatalf("%s: request = %+v, err = %v", test.pipeline, request, err)
		}
		var steps [][]string
		for _, step := range request.Steps {
			steps = append(steps, step.Skills)
		}
		if !slices.EqualFunc(steps, test.steps, slices.Equal[[]string]) {
			t.Errorf("%s: the steps name the skills %q, want %q", test.pipeline, steps, test.steps)
		}
		want := maps.Clone(shared)
		for _, name := range test.carried {
			maps.Copy(want, skills[name])
		}
		if !maps.Equal(request.Files, want) {
			t.Errorf("%s: the run carries %q, want %q", test.pipeline, slices.Sorted(maps.Keys(request.Files)), slices.Sorted(maps.Keys(want)))
		}
	}
}

func TestEachRunOfAJobCarriesTheSkillsOfTheWholePipeline(t *testing.T) {
	files := map[string]string{
		"pipelines/default.yaml": "description: Build and judge.\nmerge_gate_run: judge\nsteps:\n  - name: checkout\n    run: git-clone\n  - name: build\n    run: make\n    skills: [tests]\n  - name: judge\n    run: judge.sh\n    skills: [risk]\n  - name: merge\n    run: tsune merge\n",
		"scripts/judge.sh":       "#!/bin/sh\n",
	}
	for _, name := range []string{"tests", "risk", "spare"} {
		files["skills/"+name+"/SKILL.md"] = "---\nname: " + name + "\ndescription: How to do it.\n---\n"
	}
	e := newSnapshotEngine(t, loadSources(t, files))
	judgedPull(e)
	newJob(t, e, record.NewJob{})
	want := []string{"scripts/judge.sh", "skills/risk/SKILL.md", "skills/tests/SKILL.md"}

	first := assignRun(t, e)
	if got := slices.Sorted(maps.Keys(first.Files)); first.HeadSHA != "" || !slices.Equal(got, want) {
		t.Errorf("the first run at head %q carries %q, want %q", first.HeadSHA, got, want)
	}
	opened(t, e, first)
	gate := assignRun(t, e)
	if got := slices.Sorted(maps.Keys(gate.Files)); gate.HeadSHA != "sha1" || !slices.Equal(got, want) {
		t.Errorf("the merge gate run at head %q carries %q, want %q", gate.HeadSHA, got, want)
	}
	if got := stepList(gate); got != "checkout judge merge" || !slices.Equal(gate.Steps[1].Skills, []string{"risk"}) {
		t.Errorf("the merge gate run has the steps %s, and judge has the skills %q", got, gate.Steps[1].Skills)
	}
}
