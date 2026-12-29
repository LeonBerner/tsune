package factory

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func TestYAMLWithManyKeysDoesNotHoldUpTheControlPlane(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	var keys strings.Builder
	for i := range 145_000 {
		fmt.Fprintf(&keys, "%x:\n", 0xa0000+i)
	}
	front := "---\n" + keys.String() + "---\nOurs.\n"
	const steps = "steps:\n  - {name: build, agent: plan}\n"
	for name, files := range map[string]map[string]string{
		"a pipeline":                     {ownPipeline: steps + keys.String()},
		"a second document":              {ownPipeline: steps + "---\n" + keys.String()},
		"an agent":                       {"agents/implement.md": front},
		"a skill":                        {"skills/testing/SKILL.md": front},
		"a skill that no step uses":      {"skills/house/SKILL.md": front},
		"an agent that no step uses":     {"agents/house.md": front},
		"a pipeline that no job is on":   {"pipelines/second.yaml": keys.String()},
		"many skills that no step names": manySkills("---\n" + keys.String()[:60<<10] + "\n---\nOurs.\n"),
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			job, err := person.WithRepositoryFiles("default", files)
			if err == nil && len(job.Notes) == 0 {
				t.Error("the job starts, and no note names the file")
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("the files took %s", took)
			}
		})
	}
}

func TestAPathWithVeryManyLevelsDoesNotHoldUpTheControlPlane(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const skill = "skills/testing/"
	start := time.Now()
	mustRefuse(t, person, "default", map[string]string{skill + "SKILL.md": skillFile("testing", "Ours."), skill + strings.Repeat("a/", 200_000) + "a": ""}, skill+"a/a")
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the path took %s", took)
	}
}

func TestAMappingOfARepositoryHasAtMost100Keys(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const skill = "skills/testing/SKILL.md"
	front := "name: testing\ndescription: Ours.\n"
	for i := range 98 {
		front += fmt.Sprintf("key-%d: x\n", i)
	}
	mustTake(t, person, "default", map[string]string{skill: "---\n" + front + "---\nOurs.\n"})
	mustRefuse(t, person, "default", map[string]string{skill: "---\n" + front + "more: SECRET\n---\nOurs.\n"}, skill, "100 keys")
}

func manySkills(body string) map[string]string {
	files := map[string]string{}
	for i := range 60 {
		files[fmt.Sprintf("skills/house-%d/SKILL.md", i)] = body
	}
	return files
}

func TestNoFormOfAMergeKeyOrATagHidesAClosedKey(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const step = "steps:\n  - name: build\n    agent: plan\n"
	for name, body := range map[string]string{
		"a merge key with an empty tag":       step + "    ! <<: {run: SECRET}\n",
		"a merge key with its whole tag":      step + "    !<tag:yaml.org,2002:merge> <<: {run: SECRET}\n",
		"a merge key in quotes":               step + "    \"<<\": {run: SECRET}\n",
		"a tag from a directive":              "%TAG ! tag:yaml.org,2002:\n---\n" + step + "    !str run: SECRET\n",
		"a line that ends with U+2028":        step + "    model: opus\u2028    run: SECRET\n",
		"a value with a tag":                  "steps:\n  - name: !!str build\n    agent: plan\n",
		"a value from an alias":               "steps:\n  - name: &same plan\n    agent: *same\n",
		"an alias in the skills":              "steps:\n  - name: build\n    agent: &same plan\n    skills: [*same]\n",
		"a program of the step in the skills": step + "    skills: [testing, {run: SECRET}]\n",
	} {
		t.Run(name, func(t *testing.T) {
			mustRefuse(t, person, "default", map[string]string{ownPipeline: body}, ownPipeline)
		})
	}
}

func TestVeryLargeLimitsOfThePersonDoNotBecomeNone(t *testing.T) {
	most := fmt.Sprintf("budget: {tokens: %d}\n    timeout: 2500000h", int64(math.MaxInt64))
	person := mustFromSources(t, map[string]string{
		"agents/work.md": workAgent,
		ownPipeline:      "description: Build.\nwork: [one, two]\nsteps:\n  - name: one\n    agent: work\n    " + most + "\n  - name: two\n    agent: work\n    " + most + "\n",
	})
	job, err := person.WithRepositoryFiles("default", map[string]string{ownPipeline: stepsOf("{name: build, agent: work}")})
	if err != nil {
		t.Fatal(err)
	}
	if job.Limits.Budget == nil || job.Limits.Budget.Tokens == nil || *job.Limits.Budget.Tokens != math.MaxInt64 || job.Limits.Timeout != math.MaxInt64 {
		t.Errorf("limits = %s, want the largest ones", textOf(job.Limits))
	}
}

func TestTheSumOfVeryManyDollarsStaysANumber(t *testing.T) {
	const most = ", agent: work, budget: {tokens: 5, usd: 1.7e308}}\n"
	person := mustFromSources(t, map[string]string{
		"agents/work.md": workAgent,
		ownPipeline:      "description: Build.\nwork: [one, two, three]\nsteps:\n  - {name: one" + most + "  - {name: two" + most + "  - {name: three" + most,
	})
	job, err := person.WithRepositoryFiles("default", map[string]string{ownPipeline: stepsOf("{name: build, agent: work}")})
	if err != nil {
		t.Fatal(err)
	}
	budget := job.Limits.Budget
	if budget == nil || budget.USD == nil || budget.Tokens == nil || *budget.Tokens != 15 {
		t.Fatalf("the budget is %v, want tokens and dollars", budget)
	}
	if err := budget.Validate(); err != nil || *budget.USD < 1.7e308 {
		t.Errorf("the steps have %v dollars together, want a number that is not below one step: %v", *budget.USD, err)
	}
}

func TestAJobTakesAtMost4MebibytesFromItsRepository(t *testing.T) {
	const file = "skills/house/logo.png"
	person := mustFromSources(t, guardedFactory())
	files := map[string]string{"skills/house/SKILL.md": skillFile("house", "Ours.")}
	size := len(file) + len("skills/house/SKILL.md") + len(files["skills/house/SKILL.md"])
	files[file] = strings.Repeat("x", 4<<20-size)
	mustTake(t, person, "default", files)
	files[file] += "x"
	mustRefuse(t, person, "default", files, file)
}
