package factory

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const ownPipeline = "pipelines/default.yaml"

const guardedPipeline = `description: Build, review and publish.
harness: claude
model: opus
timeout: 2h
queue_timeout: 1h
runs_on: [gpu]
isolation: process
merge_gate_run: judge
work: [plan, implement]
budget: {tokens: 900000, usd: 50}
inputs:
  target: {description: Where to., default: staging}
on_merge: {pipeline: other}
retry:
  run_failed: {retries: 1, backoff: 1m}
push_guard:
  allow: [go.sum]
  max_files: 40
steps:
  - name: checkout
    run: checkout.sh
    timeout: 5m
  - name: plan
    agent: plan
    skills: [testing, rules]
    timeout: 10m
    idle_timeout: 20m
    budget: {tokens: 1000, usd: 2}
  - name: implement
    agent: implement
    skills: [testing, writing]
    timeout: 30m
    budget: {tokens: 2000, usd: 3}
  - name: ask
    gate: Go on?
  - name: review
    run: review.sh
    skills: [testing]
    harness: codex
    budget: {usd: 1}
  - name: approve
    gate: {message: "Ship it?", details: plan.md, timeout: 24h, send_back_to: implement}
  - name: recheck
    gate: {message: "Review again?", send_back_to: review}
  - name: check
    run: check.sh
    timeout: 15m
  - name: again
    agent: implement
    skills: [writing]
  - name: start
    trigger: {pipeline: other}
  - name: publish
    agent: publish
    skills: [writing]
    effort: high
  - name: judge
    run: judge.sh
    model: haiku
  - name: merge
    run: tsune merge --require-gate
`

func agentFile(options, prompt string) string {
	return "---\n" + options + "\n---\n" + prompt + "\n"
}

func skillFile(name, text string) string {
	return "---\nname: " + name + "\ndescription: How to do " + name + ".\n---\n" + text + "\n"
}

func guardedFactory() map[string]string {
	return map[string]string{
		ownPipeline:               guardedPipeline,
		"pipelines/other.yaml":    "description: No work part.\nsteps:\n  - name: go\n    run: go.sh\n",
		"pipelines/second.yaml":   "extends: default\ndescription: Another work part.\n",
		"agents/plan.md":          agentFile("harness: claude", "The plan of the person."),
		"agents/implement.md":     agentFile("harness: claude\nmodel: haiku", "The work of the person."),
		"agents/publish.md":       agentFile("harness: claude", "The pull request of the person."),
		"agents/judge.md":         agentFile("harness: claude", "The verdict of the person."),
		"agents/local.md":         agentFile("harness: acp\ncommand: goose acp", "The program of the person."),
		"scripts/review.sh":       "#!/bin/sh\ntsune agent implement\n",
		"scripts/judge.sh":        "#!/bin/sh\ntsune agent judge\n",
		"prompts/rules.md":        "The rules of the person.\n",
		"skills/testing/SKILL.md": skillFile("testing", "The tests of the person."),
		"skills/testing/notes.md": "The notes of the person.\n",
		"skills/writing/SKILL.md": skillFile("writing", "The words of the person."),
		"skills/rules/SKILL.md":   skillFile("rules", "Only a work step names this."),
		"skills/rules/list.md":    "The list of the person.\n",
		"skills/spare/SKILL.md":   skillFile("spare", "Only the person has this."),
	}
}

func stepsOf(steps ...string) string {
	return "steps:\n  - " + strings.Join(steps, "\n  - ") + "\n"
}

type materials struct {
	Step   runnerv1.Step
	Agents map[string]contract.Agent
	Files  map[string]string
}

func materialsOf(person *Factory, job JobFactory, step runnerv1.Step) (materials, error) {
	step = job.Pipeline.EffectiveStep(step)
	own := person.FilesFor(job.Pipeline)
	places := []map[string]string{own}
	if slices.Contains(job.Pipeline.Work, step.Name) {
		places = []map[string]string{job.Files, own}
	}
	given := materials{Step: step, Agents: map[string]contract.Agent{}, Files: map[string]string{}}
	commands := step.Run
	for _, word := range strings.Fields(step.Run) {
		commands += "\n" + own["scripts/"+word]
	}
	for name, body := range own {
		if !strings.HasPrefix(name, "agents/") && !strings.HasPrefix(name, "skills/") {
			given.Files[name] = body
		}
	}
	for _, started := range agentCall.FindAllStringSubmatch(commands, -1) {
		file := "agents/" + started[1] + ".md"
		at := slices.IndexFunc(places, func(place map[string]string) bool { return place[file] != "" })
		if at < 0 {
			return given, fmt.Errorf("step %s: the run has no %s", step.Name, file)
		}
		agent, err := contract.ParseAgent(started[1], places[at][file])
		if err == nil {
			agent, err = agent.WithOptions(step.AgentOptions)
		}
		if err != nil {
			return given, fmt.Errorf("step %s: %s: %w", step.Name, file, err)
		}
		given.Files[file], given.Agents[started[1]] = places[at][file], agent
	}
	for _, skill := range step.Skills {
		folder := "skills/" + skill + "/"
		at := slices.IndexFunc(places, func(place map[string]string) bool { return place[folder+"SKILL.md"] != "" })
		if at < 0 {
			return given, fmt.Errorf("step %s: the run has no %sSKILL.md", step.Name, folder)
		}
		for name, body := range places[at] {
			if strings.HasPrefix(name, folder) {
				given.Files[name] = body
			}
		}
	}
	return given, nil
}

func namesOf(pipeline Pipeline) []string {
	var names []string
	for _, step := range pipeline.Steps {
		names = append(names, step.Name)
	}
	return names
}

func stepNamed(t *testing.T, pipeline Pipeline, name string) runnerv1.Step {
	t.Helper()
	at := slices.IndexFunc(pipeline.Steps, func(step runnerv1.Step) bool { return step.Name == name })
	if at < 0 {
		t.Fatalf("no step %s in %v", name, namesOf(pipeline))
	}
	return pipeline.Steps[at]
}

func givenTo(t *testing.T, person *Factory, job JobFactory, step string) materials {
	t.Helper()
	given, err := materialsOf(person, job, stepNamed(t, job.Pipeline, step))
	if err != nil {
		t.Fatal(err)
	}
	return given
}

func textOf(value any) string {
	text, err := json.Marshal(value)
	if err != nil {
		return err.Error()
	}
	return string(text)
}

func replacesSteps(before Pipeline, files map[string]string) bool {
	_, has := files["pipelines/"+before.Name+".yaml"]
	return has && len(before.Work) > 0
}

func guardrailProblems(person *Factory, name string, files map[string]string, job JobFactory) []string {
	var problems []string
	differs := func(what string, got, want any) {
		if !reflect.DeepEqual(got, want) {
			problems = append(problems, fmt.Sprintf("%s: %s, want %s", what, textOf(got), textOf(want)))
		}
	}
	before, _ := person.Pipeline(name)
	alone := JobFactory{Pipeline: before}

	// The options at the top are in the options of each step.
	compared := []string{"Steps", "Work", "SendBackTo", "AgentOptions"}
	for i := range reflect.TypeFor[Pipeline]().NumField() {
		field := reflect.TypeFor[Pipeline]().Field(i)
		if field.IsExported() && !slices.Contains(compared, field.Name) {
			differs(field.Name+" of the pipeline", reflect.ValueOf(job.Pipeline).Field(i).Interface(), reflect.ValueOf(before).Field(i).Interface())
		}
	}

	var order, wantOrder []string
	outside := func(pipeline Pipeline, order *[]string) []runnerv1.Step {
		var steps []runnerv1.Step
		for _, step := range pipeline.Steps {
			if !slices.Contains(pipeline.Work, step.Name) {
				steps, *order = append(steps, step), append(*order, step.Name)
			} else if len(*order) == 0 || (*order)[len(*order)-1] != "(work)" {
				*order = append(*order, "(work)")
			}
		}
		return steps
	}
	steps, wantSteps := outside(job.Pipeline, &order), outside(before, &wantOrder)
	differs("the order of the steps", order, wantOrder)
	differs("the steps outside the work part", steps, wantSteps)
	for _, step := range wantSteps {
		want, err := materialsOf(person, alone, step)
		if err != nil {
			problems = append(problems, "without a repository: "+err.Error())
			continue
		}
		at := slices.IndexFunc(steps, func(candidate runnerv1.Step) bool { return candidate.Name == step.Name })
		if at < 0 {
			continue
		}
		got, err := materialsOf(person, job, steps[at])
		if err != nil {
			problems = append(problems, err.Error())
		}
		differs("what step "+step.Name+" gets", got, want)
	}

	problems = append(problems, carriedProblems(person, before, job.Pipeline)...)

	wantSendBack := maps.Clone(before.SendBackTo)
	if replacesSteps(before, files) && len(job.Pipeline.Work) > 0 {
		for gate, target := range wantSendBack {
			if slices.Contains(before.Work, target) {
				wantSendBack[gate] = job.Pipeline.Work[0]
			}
		}
	}
	differs("where the gates send the job back", job.Pipeline.SendBackTo, wantSendBack)
	if len(problems) > 0 {
		return problems
	}

	gotJudge, gotOK := job.Pipeline.MergeGate()
	wantJudge, wantOK := before.MergeGate()
	differs("the steps of the merge gate run", namesOf(gotJudge), namesOf(wantJudge))
	differs("the merge gate run", gotOK, wantOK)
	gotPolicy, _ := job.Pipeline.MergePolicy()
	wantPolicy, _ := before.MergePolicy()
	differs("the merge policy", gotPolicy, wantPolicy)

	differs("the harnesses of the merge gate run", job.Needs(gotJudge), person.Needs(wantJudge))
	differs("the harnesses before the merge gate run", job.Needs(job.Pipeline.BeforeMergeGate()), harnessesOf(person, job, job.Pipeline.BeforeMergeGate()))
	for _, start := range []contract.AgentOptions{{Effort: "ultra"}, {Harness: "codex"}, {Model: "sonnet"}} {
		started, wantStarted := job, alone
		started.Pipeline, wantStarted.Pipeline = job.Pipeline.WithAgentOptions(start), before.WithAgentOptions(start)
		var refused error
		for _, step := range started.Pipeline.Steps {
			got, err := materialsOf(person, started, step)
			refused = cmp.Or(refused, err)
			if at := slices.Index(namesOf(before), step.Name); at >= 0 && !slices.Contains(before.Work, step.Name) {
				want, wantErr := materialsOf(person, wantStarted, wantStarted.Pipeline.Steps[at])
				if (err == nil) != (wantErr == nil) || !reflect.DeepEqual(got.Agents, want.Agents) {
					problems = append(problems, fmt.Sprintf("step %s starts %s with %s at the start, want %s", step.Name, textOf(got.Agents), textOf(start), textOf(want.Agents)))
				}
			}
		}
		if err := job.Pipeline.CheckAgentOptions(start); (err == nil) != (refused == nil) {
			problems = append(problems, fmt.Sprintf("the check of %s at the start says %v, and the steps say %v", textOf(start), err, refused))
		}
	}
	return problems
}

func carriedProblems(person *Factory, before, after Pipeline) []string {
	var problems []string
	judge, _ := before.MergeGate()
	afterJudge, _ := after.MergeGate()
	for _, part := range []struct {
		name          string
		before, after Pipeline
	}{{"the whole pipeline", before, after}, {"the runs before the merge gate run", before.BeforeMergeGate(), after.BeforeMergeGate()}, {"the merge gate run", judge, afterJudge}} {
		carried := person.FilesFor(part.after)
		for _, file := range slices.Sorted(maps.Keys(person.FilesFor(part.before))) {
			if _, ok := carried[file]; !ok {
				problems = append(problems, part.name+" loses "+file+" of the person")
			}
		}
		for file, body := range carried {
			if body != person.Sources[file] {
				problems = append(problems, part.name+" has other bytes of "+file)
			}
		}
	}
	return problems
}

func harnessesOf(person *Factory, job JobFactory, part Pipeline) []string {
	needs := map[string]bool{}
	for _, step := range part.Steps {
		given, _ := materialsOf(person, job, step)
		for _, agent := range given.Agents {
			if _, acp := contract.ACPProgram(agent.Harness); acp || agent.Program == "" {
				needs[agent.Harness] = true
			}
		}
	}
	return slices.AppendSeq(make([]string, 0, len(needs)), slices.Values(slices.Sorted(maps.Keys(needs))))
}

func wantLimits(before Pipeline) WorkLimits {
	tokens, usd := new(int64), new(float64)
	var timeout time.Duration
	timed := true
	for _, name := range before.Work {
		at := slices.Index(namesOf(before), name)
		if at < 0 {
			continue
		}
		step := before.Steps[at]
		budget := cmp.Or(step.Budget, &runnerv1.Budget{})
		if tokens != nil && budget.Tokens != nil {
			*tokens += *budget.Tokens
		} else {
			tokens = nil
		}
		if usd != nil && budget.USD != nil {
			*usd += *budget.USD
		} else {
			usd = nil
		}
		timed = timed && step.TimeoutMillis > 0
		timeout += time.Duration(step.TimeoutMillis) * time.Millisecond
	}
	limits := WorkLimits{Budget: &runnerv1.Budget{Tokens: tokens, USD: usd}}
	if timed {
		limits.Timeout = timeout
	}
	return limits
}

func sameLimits(a, b WorkLimits) bool {
	near := func(x, y *float64) bool {
		return x == nil && y == nil || x != nil && y != nil && *x-*y < 1e-9 && *y-*x < 1e-9
	}
	budgetA, budgetB := cmp.Or(a.Budget, &runnerv1.Budget{}), cmp.Or(b.Budget, &runnerv1.Budget{})
	return sameValue(budgetA.Tokens, budgetB.Tokens) && near(budgetA.USD, budgetB.USD) && a.Timeout == b.Timeout
}

func idleOf(step runnerv1.Step) time.Duration {
	if step.IdleTimeoutMillis == 0 {
		return runnerv1.DefaultIdleTimeout
	}
	return time.Duration(step.IdleTimeoutMillis) * time.Millisecond
}

func workProblems(person *Factory, name string, files map[string]string, job JobFactory) []string {
	var problems []string
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	before, _ := person.Pipeline(name)
	used := map[string]bool{}
	for _, name := range job.Pipeline.Work {
		at := slices.Index(namesOf(job.Pipeline), name)
		if at < 0 {
			problem("the work part names %s, which is no step", name)
			continue
		}
		step := job.Pipeline.Steps[at]
		agent, isAgent := strings.CutPrefix(step.Run, "tsune agent ")
		if step.Gate != nil || step.Trigger != nil || !isAgent || !validName.MatchString(agent) || !validName.MatchString(name) {
			problem("work step %q does more than start one agent: %s", name, textOf(step))
			continue
		}
		used["agents/"+agent+".md"] = true
		for _, skill := range step.Skills {
			used["skills/"+skill] = true
		}
		given, err := materialsOf(person, job, step)
		if err != nil {
			problem("%v", err)
			continue
		}
		if _, repositorys := job.Files["agents/"+agent+".md"]; repositorys {
			started := given.Agents[agent]
			if _, acp := contract.ACPProgram(started.Harness); acp || started.Harness == "acp" || started.Program != "" || len(started.Args) > 0 {
				problem("agent %s of the repository names the program %q", agent, started.Program)
			}
		}
		size := 0
		for _, skill := range step.Skills {
			size += len(given.Files["skills/"+skill+"/SKILL.md"])
		}
		if size > 64<<10 {
			problem("the SKILL.md files of step %s have %d bytes", name, size)
		}
	}
	size := 0
	for file, body := range job.Files {
		size += len(file) + len(body)
		root := file
		if parts := strings.SplitN(file, "/", 3); len(parts) == 3 {
			root = parts[0] + "/" + parts[1]
		}
		if !used[root] || !runnerv1.FilePath.MatchString(file) || path.Clean(file) != file {
			problem("the run carries %q, which no work step names", file)
		}
		if written, ok := files[file]; !ok || written != body {
			problem("the run carries %s with other bytes than the repository has", file)
		}
	}
	if size > 1<<20 {
		problem("the run carries %d bytes of the repository", size)
	}
	problems = append(problems, unwritable(job.Files)...)
	if len(job.Notes) > 21 {
		problem("the job has %d notes", len(job.Notes))
	}
	folded := map[string]bool{}
	for _, name := range namesOf(job.Pipeline) {
		if folded[strings.ToLower(name)] {
			problem("two steps have the name %s", name)
		}
		folded[strings.ToLower(name)] = true
	}
	if !replacesSteps(before, files) {
		if !sameLimits(job.Limits, WorkLimits{}) {
			problem("the steps of the person share the limits %s", textOf(job.Limits))
		}
		return append(problems, keptStepProblems(before, job.Pipeline)...)
	}
	if len(job.Pipeline.Work) < 1 || len(job.Pipeline.Work) > 10 {
		problem("the repository has %d steps", len(job.Pipeline.Work))
	}
	limits := wantLimits(before)
	shared := cmp.Or(limits.Budget, &runnerv1.Budget{})
	if !sameLimits(job.Limits, limits) {
		problem("the limits are %s, want %s", textOf(job.Limits), textOf(limits))
	}
	var idle time.Duration
	for _, step := range before.Steps {
		if slices.Contains(before.Work, step.Name) {
			idle = max(idle, idleOf(step))
		}
	}
	for _, step := range job.Pipeline.Steps {
		if !slices.Contains(job.Pipeline.Work, step.Name) {
			continue
		}
		if got := idleOf(step); got != idle {
			problem("step %s can print nothing for %s, want %s", step.Name, got, idle)
		}
		if own := step.Budget; own != nil && (above(own.Tokens, shared.Tokens) || above(own.USD, shared.USD)) || time.Duration(step.TimeoutMillis)*time.Millisecond > limits.Timeout {
			problem("the own limits of step %s are above those of the work part: %s", step.Name, textOf(step))
		}
	}
	return problems
}

func unwritable(files map[string]string) []string {
	var problems []string
	folders := map[string]bool{}
	for file := range files {
		names := strings.Split(file, "/")
		if names[0] == "agents" {
			names = strings.Split(strings.TrimSuffix(file, ".md"), "/")
		}
		if strings.Contains(file, "..") || len(file) > 512 || len(names) > 10 || slices.ContainsFunc(names, func(name string) bool { return len(name) > 100 }) {
			problems = append(problems, fmt.Sprintf("the run carries %.200q, which has a wrong path", file))
		}
		for folder := path.Dir(file); folder != "."; folder = path.Dir(folder) {
			folders[strings.ToLower(folder)] = true
		}
	}
	for file := range files {
		if folders[strings.ToLower(file)] {
			problems = append(problems, fmt.Sprintf("the run carries %q as a file and as a folder", file))
		}
	}
	if len(files) > 1000 {
		problems = append(problems, fmt.Sprintf("the run carries %d files", len(files)))
	}
	return problems
}

func above[T int64 | float64](own, limit *T) bool {
	return own != nil && (limit == nil || *own > *limit)
}

func keptStepProblems(before, after Pipeline) []string {
	without := func(pipeline Pipeline) []runnerv1.Step {
		steps := slices.Clone(pipeline.Steps)
		for i := range steps {
			steps[i].AgentOptions = contract.AgentOptions{}
		}
		return steps
	}
	if !slices.Equal(before.Work, after.Work) || !reflect.DeepEqual(without(before), without(after)) {
		return []string{fmt.Sprintf("the steps of the person are now %s, want %s", textOf(after.Steps), textOf(before.Steps))}
	}
	return nil
}

func mustTake(t *testing.T, person *Factory, name string, files map[string]string) JobFactory {
	t.Helper()
	job, err := person.WithRepositoryFiles(name, files)
	if err != nil {
		t.Fatalf("the job fails: %v", err)
	}
	for _, problem := range append(guardrailProblems(person, name, files, job), workProblems(person, name, files, job)...) {
		t.Error(problem)
	}
	return job
}

func mustRefuse(t *testing.T, person *Factory, name string, files map[string]string, wants ...string) {
	t.Helper()
	_, err := person.WithRepositoryFiles(name, files)
	if err == nil {
		t.Fatal("the job starts, want an error")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to name %q", err, want)
		}
	}
	mustNotShow(t, err.Error())
}

func mustNotShow(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(strings.ToUpper(text), "SECRET") {
		t.Errorf("%q shows the content of a file", text)
	}
	if strings.Contains(text, "\nFORGED") || strings.ContainsFunc(text, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		t.Errorf("%q can forge a line of the output", text)
	}
	if !utf8.ValidString(text) {
		t.Errorf("%q is no UTF-8", text)
	}
}

func mustNote(t *testing.T, job JobFactory, files ...string) {
	t.Helper()
	for _, note := range job.Notes {
		mustNotShow(t, note)
	}
	if len(files) == 0 && len(job.Notes) > 0 {
		t.Errorf("notes = %q, want none", job.Notes)
	}
	for _, file := range files {
		if !slices.ContainsFunc(job.Notes, func(note string) bool { return strings.Contains(note, file) }) {
			t.Errorf("notes = %q, want one that names %s", job.Notes, file)
		}
	}
}
