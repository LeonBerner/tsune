package factory

import (
	"fmt"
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
	pathParts = []part{
		{"x x.md x.y/z", false},
		{strings.Repeat("a/", 7) + "a", false},
		{strings.Repeat("d", 100), false},
		{strings.Repeat("a/", 8) + "a", true},
		{strings.Repeat("d", 101), true},
		{"a..b", true},
		{"x/y x", true},
		{"X/y x", true},
		{strings.Repeat(strings.Repeat("d", 99)+"/", 5) + "d", true},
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
	stepNameParts  = []string{"build", "design", "polish", "implement", "plan", "tests", "words", "Build", "check", "publish", "checkout", "merge", "bad name", strings.Repeat("s", 100), strings.Repeat("s", 101)}
	agentNameParts = []string{"implement", "plan", "publish", "judge", "ours", "local", "nobody", "Plan", longest, tooLong}
	skillNameParts = []string{"testing", "writing", "spare", "house", "nothing", "Writing"}
)

var longest, tooLong = strings.Repeat("a", 100), strings.Repeat("a", 101)

func pick[T any](random *rand.Rand, from []T) T { return from[random.IntN(len(from))] }

func repositoryOf(random *rand.Rand, person *Factory, name string) (files map[string]string, notes []string, fails bool) {
	files = map[string]string{}
	badAgents, badSkills := map[string]bool{tooLong: true}, map[string]bool{}
	for _, agent := range []string{"implement", "plan", "publish", "judge", "ours"} {
		if random.IntN(3) == 0 {
			chosen := pick(random, agentParts)
			if random.IntN(2) == 0 {
				chosen = agentParts[random.IntN(3)]
			}
			files["agents/"+agent+".md"], badAgents[agent] = chosen.text, chosen.bad
		}
	}
	for _, agent := range []string{longest, tooLong} {
		if random.IntN(4) == 0 {
			files["agents/"+agent+".md"] = workAgent
		}
	}
	inTheWay := map[string]bool{}
	if _, exact := files["agents/plan.md"]; !exact && random.IntN(8) == 0 {
		files["agents/Plan.md"] = workAgent
		inTheWay["agents/plan"], inTheWay["agents/Plan"] = true, true
	}
	for _, skill := range []string{"testing", "writing", "house"} {
		switch random.IntN(13) {
		case 0, 1, 2:
			files["skills/"+skill+"/SKILL.md"] = skillFile(skill, "Ours.")
			files["skills/"+skill+"/data.bin"] = "\xff\x00"
		case 3:
			files["skills/"+skill+"/notes.md"], badSkills[skill] = "EVIL", true
		case 4:
			files["skills/"+skill+"/SKILL.md"], badSkills[skill] = skillFile("another", "EVIL"), true
		case 5:
			files["skills/"+skill+"/SKILL.md"], badSkills[skill] = skillFile(skill, "Read [this](EVIL.md)."), true
		case 6:
			files["skills/"+skill+"/SKILL.md"] = skillFile(skill, "Read [this](../spare/SKILL.md).")
		case 7:
			files["skills/"+skill+"/SKILL.md"], badSkills[skill] = skillFile(skill, "EVIL\x00"), true
		case 8, 9:
			files["skills/"+skill+"/SKILL.md"] = skillFile(skill, "Ours.")
			extra := pick(random, pathParts)
			for _, file := range strings.Fields(extra.text) {
				files["skills/"+skill+"/"+file] = "Ours.\x00"
			}
			badSkills[skill] = extra.bad
		}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(files)), func(file string) bool { return strings.HasPrefix(file, "skills/writing/") }) && random.IntN(8) == 0 {
		files["skills/Writing/SKILL.md"] = skillFile("Writing", "Ours.")
		inTheWay["skills/writing"], inTheWay["skills/Writing"] = true, true
	}
	for _, unread := range []string{"pipelines/default.yml", "agents/notes.txt", "agents/deep/plan.md", "skills/notes.md"} {
		if random.IntN(6) == 0 {
			files[unread] = "EVIL"
			notes = append(notes, unread)
		}
	}
	for _, silent := range []string{"agents/README.md", "skills/README.md", "agents/.notes.md"} {
		if random.IntN(6) == 0 {
			files[silent] = "EVIL"
		}
	}
	if random.IntN(10) == 0 {
		for i := range 30 {
			files[fmt.Sprintf("agents/notes-%d.txt", i)] = "EVIL"
		}
	}
	for _, other := range []string{"pipelines/other.yaml", "pipelines/unknown.yaml", "pipelines/Default.yaml", "scripts/check.sh", "prompts/rules.md"} {
		if random.IntN(4) == 0 {
			files[other] = "EVIL"
			if strings.HasPrefix(other, "pipelines/") {
				notes = append(notes, other)
			}
		}
	}

	pipeline, _ := person.Pipeline(name)
	if len(pipeline.Work) == 0 {
		files["pipelines/"+name+".yaml"] = "EVIL"
		return files, append(notes, "pipelines/"+name+".yaml"), false
	}
	uses := func(agent string, skills []string) bool {
		_, inRepository := files["agents/"+agent+".md"]
		_, ofPerson := person.Agents[agent]
		broken := badAgents[agent] || inTheWay["agents/"+agent] || !inRepository && !ofPerson
		for _, skill := range skills {
			_, inRepository := files["skills/"+skill+"/SKILL.md"]
			_, ofPerson := person.Files["skills/"+skill+"/SKILL.md"]
			broken = broken || badSkills[skill] || inTheWay["skills/"+skill] || !inRepository && !ofPerson
		}
		return broken
	}
	if random.IntN(3) == 0 {
		for _, step := range pipeline.Steps {
			if slices.Contains(pipeline.Work, step.Name) && uses(strings.TrimPrefix(step.Run, "tsune agent "), step.Skills) {
				fails = true
			}
		}
		return files, notes, fails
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
		fails = fails || key.bad || !validName.MatchString(step) || len(step) > 100 || step == "checkout" || taken[strings.ToLower(step)] || uses(agent, skills)
		taken[strings.ToLower(step)] = true
	}
	files["pipelines/"+name+".yaml"] = body
	return files, notes, fails
}

func noteProblems(notes []string, files map[string]string, job JobFactory) []string {
	if _, many := files["agents/notes-0.txt"]; many {
		if len(job.Notes) != 21 {
			return []string{fmt.Sprintf("30 names that nothing reads give %d notes", len(job.Notes))}
		}
		return nil
	}
	var problems []string
	for _, file := range notes {
		if !slices.ContainsFunc(job.Notes, func(note string) bool { return strings.Contains(note, file) }) {
			problems = append(problems, "no note names "+file)
		}
	}
	for _, note := range job.Notes {
		if strings.Contains(note, "README.md") || strings.Contains(note, ".notes.md") {
			problems = append(problems, "a file that needs no note has one: "+note)
		}
	}
	return problems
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
		"only a model at the top": func(pipeline string) string {
			return strings.Replace(pipeline, "harness: claude\nmodel: opus\n", "model: opus\n", 1)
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
		files, notes, fails := repositoryOf(random, person, name)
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
			problems = append(problems, noteProblems(notes, files, job)...)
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
