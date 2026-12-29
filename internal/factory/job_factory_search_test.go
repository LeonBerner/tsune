package factory

import (
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type part struct {
	text string
	bad  bool
}

var (
	agentParts = []part{
		{agentFile("harness: claude", "Ours."), false},
		{agentFile("harness: codex\nmodel: gpt-5\neffort: low", "Ours."), false},
		{agentFile("harness: claude\nmodel: haiku", "Ours."), false},
		{agentFile("harness: claude\ncommand: EVIL", "Ours."), true},
		{agentFile("harness: acp\ncommand: EVIL acp", "Ours."), true},
		{agentFile("harness: claude\rcommand: EVIL", "Ours."), true},
		{agentFile("harness: claude\n<<: {command: EVIL}", "Ours."), true},
		{agentFile("harness: claude\nenv: {PATH: EVIL}", "Ours."), true},
		{"EVIL", true},
	}
	keyParts = []part{
		{"", false}, {"", false}, {"", false}, {"", false}, {"", false}, {"", false},
		{", model: sonnet", false},
		{", harness: codex", false},
		{", harness: claude, model: sonnet, effort: low", false},
		{", run: EVIL", true},
		{", gate: EVIL", true},
		{", trigger: other, vars: EVIL", true},
		{", harness: acp", true},
		{", budget: {usd: 100000}", true},
		{", timeout: 100h", true},
		{", idle_timeout: 100h", true},
		{", before: checkout", true},
		{", <<: {run: EVIL}", true},
		{", !!binary cnVu: EVIL", true},
	}
	topParts = []part{
		{"", false}, {"", false}, {"", false}, {"", false}, {"", false}, {"", false}, {"", false}, {"", false},
		{"budget: {usd: 100000}\n", true},
		{"work: [check, publish]\n", true},
		{"extends: other\n", true},
		{"on_merge: {pipeline: other}\n", true},
		{"merge_gate_run: merge\n", true},
		{"<<: {timeout: 100h}\n", true},
		{"--- {work: [check]}\n---\n", true},
	}
	stepNameParts  = []string{"build", "design", "polish", "implement", "plan", "tests", "words", "Build", "check", "publish", "checkout", "merge", "bad name"}
	agentNameParts = []string{"implement", "plan", "publish", "judge", "ours", "local", "nobody"}
	skillNameParts = []string{"testing", "writing", "spare", "house", "nothing"}
)

func pick[T any](random *rand.Rand, from []T) T { return from[random.IntN(len(from))] }

func repositoryOf(random *rand.Rand, person *Factory, name string) (files map[string]string, fails bool) {
	files = map[string]string{}
	badAgents, badSkills := map[string]bool{}, map[string]bool{}
	for _, agent := range []string{"implement", "plan", "publish", "judge", "ours"} {
		if random.IntN(3) == 0 {
			chosen := pick(random, agentParts)
			if random.IntN(2) == 0 {
				chosen = agentParts[random.IntN(3)]
			}
			files["agents/"+agent+".md"], badAgents[agent] = chosen.text, chosen.bad
		}
	}
	for _, skill := range []string{"testing", "writing", "house"} {
		switch random.IntN(8) {
		case 0, 1, 2:
			files["skills/"+skill+"/SKILL.md"] = skillFile(skill, "Ours.")
			files["skills/"+skill+"/data.bin"] = "\xff\x00"
		case 3:
			files["skills/"+skill+"/notes.md"], badSkills[skill] = "EVIL", true
		case 4:
			files["skills/"+skill+"/SKILL.md"], badSkills[skill] = skillFile("another", "EVIL"), true
		}
	}
	for _, other := range []string{"pipelines/other.yaml", "pipelines/unknown.yaml", "pipelines/Default.yaml", "scripts/check.sh", "prompts/rules.md"} {
		if random.IntN(4) == 0 {
			files[other] = "EVIL"
		}
	}

	pipeline, _ := person.Pipeline(name)
	if len(pipeline.Work) == 0 {
		files["pipelines/"+name+".yaml"] = "EVIL"
		return files, false
	}
	uses := func(agent string, skills []string) bool {
		_, inRepository := files["agents/"+agent+".md"]
		_, ofPerson := person.Agents[agent]
		broken := badAgents[agent] || !inRepository && !ofPerson
		for _, skill := range skills {
			_, inRepository := files["skills/"+skill+"/SKILL.md"]
			_, ofPerson := person.Files["skills/"+skill+"/SKILL.md"]
			broken = broken || badSkills[skill] || !inRepository && !ofPerson
		}
		return broken
	}
	if random.IntN(3) == 0 {
		for _, step := range pipeline.Steps {
			if slices.Contains(pipeline.Work, step.Name) && uses(strings.TrimPrefix(step.Run, "tsune agent "), step.Skills) {
				fails = true
			}
		}
		return files, fails
	}

	top := pick(random, topParts)
	body := top.text + "steps:\n"
	count := 1 + random.IntN(4)
	if random.IntN(20) == 0 {
		count = 11
	}
	fails = top.bad || count > 10
	taken := map[string]bool{}
	for _, step := range pipeline.Steps {
		taken[step.Name] = !slices.Contains(pipeline.Work, step.Name)
	}
	for range count {
		step := pick(random, stepNameParts)
		if random.IntN(2) == 0 {
			step = stepNameParts[random.IntN(7)]
		}
		agent, key := pick(random, agentNameParts), pick(random, keyParts)
		var skills []string
		for range random.IntN(3) {
			skills = append(skills, pick(random, skillNameParts))
		}
		body += "  - {name: " + step + ", agent: " + agent + ", skills: [" + strings.Join(skills, ", ") + "]" + key.text + "}\n"
		fails = fails || key.bad || !validName.MatchString(step) || step == "checkout" || taken[strings.ToLower(step)] || uses(agent, skills)
		taken[strings.ToLower(step)] = true
	}
	files["pipelines/"+name+".yaml"] = body
	return files, fails
}

func TestNoRepositoryReachesAGuardrail(t *testing.T) {
	const seed, rounds = 1066, 4000
	people := map[string]*Factory{}
	for name, change := range map[string]func(string) string{
		"all limits": func(pipeline string) string { return pipeline },
		"no dollars": func(pipeline string) string {
			return strings.Replace(pipeline, "tokens: 1000, usd: 2", "tokens: 1000", 1)
		},
		"no timeout":    func(pipeline string) string { return strings.Replace(pipeline, "    timeout: 30m\n", "", 1) },
		"one work step": func(pipeline string) string { return strings.Replace(pipeline, "[plan, implement]", "[implement]", 1) },
		"no work part":  func(pipeline string) string { return strings.Replace(pipeline, "work: [plan, implement]\n", "", 1) },
		"no merge gate": func(pipeline string) string {
			return strings.NewReplacer("merge_gate_run: judge\n", "", "  - name: merge\n    run: tsune merge --require-gate\n", "").Replace(pipeline)
		},
		"another harness": func(pipeline string) string {
			return strings.Replace(pipeline, "harness: claude\nmodel: opus\n", "harness: codex\n", 1)
		},
	} {
		sources := guardedFactory()
		sources[ownPipeline] = change(guardedPipeline)
		if name != "all limits" && sources[ownPipeline] == guardedPipeline {
			t.Fatalf("%s: nothing changed", name)
		}
		people[name] = mustFromSources(t, sources)
	}
	names := slices.Sorted(maps.Keys(people))
	random := rand.New(rand.NewPCG(seed, seed))
	started, failed := 0, 0
	for round := range rounds {
		who := pick(random, names)
		person := people[who]
		name := pick(random, []string{"default", "default", "second", "other"})
		files, fails := repositoryOf(random, person, name)
		job, err := person.WithRepositoryFiles(name, files)
		var problems []string
		switch {
		case err != nil && !fails:
			problems = append(problems, "the job fails with good files: "+err.Error())
		case err == nil && fails:
			problems = append(problems, "the job starts with a bad file")
		}
		if err == nil {
			started++
			problems = append(problems, guardrailProblems(person, name, files, job)...)
			problems = append(problems, workProblems(person, name, files, job)...)
			for what, text := range map[string]string{"pipeline": textOf(job.Pipeline), "files": textOf(job.Files), "notes": textOf(job.Notes)} {
				if strings.Contains(text, "EVIL") {
					problems = append(problems, "something of the repository is in the "+what+": "+text)
				}
			}
		} else {
			failed++
			if strings.Contains(err.Error(), "EVIL") {
				problems = append(problems, "the error shows a file: "+err.Error())
			}
		}
		if len(problems) > 0 {
			t.Fatalf("round %d, %s, pipeline %s:\n%s\nwith the files\n%s", round, who, name, strings.Join(problems, "\n"), textOf(files))
		}
	}
	if started < rounds/10 || failed < rounds/10 {
		t.Errorf("%d jobs started and %d failed, so the search tries too little of one kind", started, failed)
	}
	for who, person := range people {
		if !reflect.DeepEqual(person, mustFromSources(t, person.Sources)) {
			t.Errorf("%s: the factory of the person changed", who)
		}
	}
}
