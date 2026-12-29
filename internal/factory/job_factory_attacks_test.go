package factory

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestYAMLOfARepositoryDoesNotHoldUpTheControlPlane(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	keys := func(count int) string {
		names := make([]string, count)
		for i := range names {
			names[i] = fmt.Sprintf("%c%03x", 'g'+i>>12, i&0xfff)
		}
		return strings.Join(names, ",")
	}
	const steps, options, about = "{steps: [{name: build, agent: plan}], ", "{harness: claude, ", "{name: testing, description: Ours., "
	oneMapping := keys(12_500) + "}\n"
	manyMappings := "more: [" + strings.Repeat("{"+keys(90)+"},", 135) + "]}\n"
	tooLong := "more: [" + strings.Repeat("a,", 100_000) + "]}\n"
	for _, place := range []struct{ name, file, before, after string }{
		{"a pipeline", ownPipeline, steps, ""},
		{"a second document", ownPipeline, steps + "}\n---\n{", ""},
		{"a pipeline that no job is on", "pipelines/second.yaml", steps, ""},
		{"an agent", "agents/implement.md", "---\n" + options, "---\nOurs.\n"},
		{"an agent that no step uses", "agents/house.md", "---\n" + options, "---\nOurs.\n"},
		{"a skill", "skills/testing/SKILL.md", "---\n" + about, "---\nOurs.\n"},
		{"a skill that no step uses", "skills/house/SKILL.md", "---\n" + strings.Replace(about, "testing", "house", 1), "---\nOurs.\n"},
	} {
		read := func(yaml string) func() {
			files := map[string]string{place.file: place.before + yaml + place.after}
			return func() {
				job, err := person.WithRepositoryFiles("default", files)
				if err == nil && len(job.Notes) == 0 && yaml != manyMappings {
					t.Error("the job starts, and no note names the file")
				}
			}
		}
		t.Run(place.name+" that is too long", func(t *testing.T) {
			if large := largeBytesOf(t, read(tooLong)); large > 6*int64(len(tooLong)) {
				t.Errorf("the job allocates %d KiB in large pieces for %d KiB of YAML", large>>10, len(tooLong)>>10)
			}
		})
		if place.name == "a second document" {
			continue
		}
		t.Run(place.name+" with many keys in one mapping", func(t *testing.T) {
			if times := timesSlower(read(oneMapping), read(manyMappings), 3); times > 3 {
				t.Errorf("the keys take %.1f times as long in one mapping as in many", times)
			}
		})
	}
}

func TestAPathWithVeryManyLevelsDoesNotHoldUpTheControlPlane(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	const skill = "skills/testing/"
	refuse := func(path string) func() {
		files := map[string]string{skill + "SKILL.md": skillFile("testing", "Ours."), skill + path: ""}
		return func() { mustRefuse(t, person, "default", files, skill+path[:3]) }
	}
	if times := timesSlower(refuse(strings.Repeat("a/", 20_000)+"a"), refuse(strings.Repeat("aa", 20_000)+"a"), 100); times > 100 {
		t.Errorf("the path takes %.0f times as long as a path of the same length with one name", times)
	}
}

func timesSlower(work, reference func(), limit float64) float64 {
	took := func(work func()) time.Duration {
		start := time.Now()
		work()
		return time.Since(start)
	}
	fastest, fastestReference := took(work), took(reference)
	for range 4 {
		if float64(fastest) <= limit*float64(fastestReference) {
			break
		}
		fastest, fastestReference = min(fastest, took(work)), min(fastestReference, took(reference))
	}
	return float64(fastest) / float64(fastestReference)
}

func largeBytesOf(t *testing.T, work func()) int64 {
	t.Helper()
	defer func(rate int) { runtime.MemProfileRate = rate }(runtime.MemProfileRate)
	runtime.MemProfileRate = 1
	profile := func(records []runtime.MemProfileRecord) []runtime.MemProfileRecord {
		runtime.GC()
		runtime.GC()
		count, ok := runtime.MemProfile(records, true)
		if !ok {
			t.Fatalf("the memory profile has %d records", count)
		}
		return records[:count]
	}
	total := func(records []runtime.MemProfileRecord) (bytes int64) {
		for _, record := range records {
			if record.AllocBytes >= record.AllocObjects*64<<10 {
				bytes += record.AllocBytes
			}
		}
		return bytes
	}
	before, after := make([]runtime.MemProfileRecord, 50_000), make([]runtime.MemProfileRecord, 50_000)
	before = profile(before)
	work()
	return total(profile(after)) - total(before)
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
