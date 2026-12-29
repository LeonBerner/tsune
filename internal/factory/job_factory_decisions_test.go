package factory

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func TestAPipelineWithNoCheckoutHasNoMergeGateRun(t *testing.T) {
	pipeline := Pipeline{Name: "default", MergeGateRun: "judge", Work: []string{"build"}, Steps: []runnerv1.Step{{Name: "build", Run: "tsune agent work"}, {Name: "judge", Run: "judge.sh"}}}
	defer func() {
		if problem := recover(); problem != nil {
			t.Errorf("MergeGate panics: %v", problem)
		}
	}()
	if part, ok := pipeline.MergeGate(); ok || !reflect.DeepEqual(part, Pipeline{}) {
		t.Errorf("MergeGate = %s, %v, want an empty pipeline and false", textOf(part), ok)
	}
}

func TestTwoNamesOfARepositoryThatDifferOnlyInCaseFailTheJobThatUsesOne(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	agents := map[string]string{"agents/implement.md": workAgent, "agents/Implement.md": workAgent}
	skills := map[string]string{"skills/house/SKILL.md": skillFile("house", "Ours."), "skills/House/SKILL.md": skillFile("House", "Ours.")}
	for _, test := range []struct {
		name  string
		files map[string]string
		step  string
		wants []string
	}{
		{"a step of the person uses the agent", agents, "", []string{"agents/implement.md", "agents/Implement.md"}},
		{"a step uses the agent in the case of the person", agents, "{name: build, agent: implement}", []string{"agents/implement.md", "agents/Implement.md"}},
		{"a step uses the agent in the other case", agents, "{name: build, agent: Implement}", []string{"agents/implement.md", "agents/Implement.md"}},
		{"a step uses a skill that only the repository has", skills, "{name: build, agent: plan, skills: [house]}", []string{"skills/house", "skills/House"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := map[string]string{}
			for file, body := range test.files {
				files[file] = body
			}
			if test.step != "" {
				files[ownPipeline] = stepsOf(test.step)
			}
			mustRefuse(t, person, "default", files, test.wants...)
		})
	}
	t.Run("no step uses one of them", func(t *testing.T) {
		mustNote(t, mustTake(t, person, "default", skills))
	})
}

func TestALinkToAFileOfEitherLevelIsFine(t *testing.T) {
	sources := guardedFactory()
	sources["skills/writing/SKILL.md"] = skillFile("writing", "Read [the notes](../testing/notes.md).")
	person := mustFromSources(t, sources)
	noNotes := skillFile("testing", "Ours, with no notes.")
	t.Run("a skill of the person links into a skill that the repository replaces without the file", func(t *testing.T) {
		mustNote(t, mustTake(t, person, "default", map[string]string{"skills/testing/SKILL.md": noNotes}))
	})
	t.Run("a skill of the repository links to a file that only the version of the person has", func(t *testing.T) {
		mustNote(t, mustTake(t, person, "default", map[string]string{"skills/testing/SKILL.md": noNotes, "skills/writing/SKILL.md": sources["skills/writing/SKILL.md"]}))
	})
}

func TestAnErrorListsAtMost20Problems(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	name := func(i int) string { return "zz" + string(rune('a'+i/26)) + string(rune('a'+i%26)) }
	missingSkills := func(count int) string {
		var steps []string
		for first := 0; first < count; first += 10 {
			var skills []string
			for i := first; i < min(first+10, count); i++ {
				skills = append(skills, name(i))
			}
			steps = append(steps, fmt.Sprintf("{name: build-%s, agent: plan, skills: [%s]}", name(first)[2:], strings.Join(skills, ", ")))
		}
		return stepsOf(steps...)
	}
	unknownKeys := func(count int) string {
		body := stepsOf("{name: build, agent: plan}")
		for i := range count {
			body += name(i) + ": 1\n"
		}
		return body
	}
	for what, body := range map[string]func(int) string{"skills that do not exist": missingSkills, "keys that nobody knows": unknownKeys} {
		for _, test := range []struct {
			count  int
			others string
		}{{20, ""}, {21, "1"}, {57, "37"}} {
			t.Run(fmt.Sprintf("%d %s", test.count, what), func(t *testing.T) {
				_, err := person.WithRepositoryFiles("default", map[string]string{ownPipeline: body(test.count)})
				if err == nil {
					t.Fatal("the job starts, want an error")
				}
				named := map[string]bool{}
				for _, each := range regexp.MustCompile(`\bzz[a-z]{2}\b`).FindAllString(err.Error(), -1) {
					named[each] = true
				}
				if len(named) != 20 {
					t.Errorf("the error names %d problems, want 20: %v", len(named), err)
				}
				lines := strings.Split(err.Error(), "\n")
				last := regexp.MustCompile(`\d+`).FindAllString(lines[len(lines)-1], -1)
				if test.others != "" && !slices.Contains(last, test.others) {
					t.Errorf("the last line is %q, want it to give the number %s", lines[len(lines)-1], test.others)
				}
				if want := 20 + min(len(test.others), 1); len(lines) != want {
					t.Errorf("the error has %d lines, want %d: %v", len(lines), want, err)
				}
			})
		}
	}
}

func TestEachStepOfARepositoryGetsTheLongestTimeoutOfThePerson(t *testing.T) {
	for _, test := range []struct {
		name, one, two string
		each, together time.Duration
		fitsInOneHour  bool
	}{
		{"two steps of 40 minutes", ", timeout: 40m", ", timeout: 40m", 40 * time.Minute, 80 * time.Minute, true},
		{"the first step is the longest", ", timeout: 50m", ", timeout: 10m", 50 * time.Minute, time.Hour, true},
		{"the last step is the longest", ", timeout: 10m", ", timeout: 50m", 50 * time.Minute, time.Hour, true},
		{"one step has no timeout", ", timeout: 40m", "", 0, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, map[string]string{
				"agents/work.md": workAgent,
				ownPipeline: "description: Build.\ntimeout: 3h\nwork: [one, two]\nsteps:\n  - {name: checkout, run: checkout.sh, timeout: 5m}\n" +
					"  - {name: one, agent: work" + test.one + "}\n  - {name: two, agent: work" + test.two + "}\n",
			})
			own, _ := person.Pipeline("default")
			if fits := own.FitsInAToken("default", time.Hour, time.Hour) == nil; fits != test.fitsInOneHour {
				t.Fatalf("the pipeline of the person fits = %v, want %v", fits, test.fitsInOneHour)
			}
			job := mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf("{name: first, agent: work}", "{name: second, agent: work}", "{name: third, agent: work}")})
			for _, name := range job.Pipeline.Work {
				if got := time.Duration(stepNamed(t, job.Pipeline, name).TimeoutMillis) * time.Millisecond; got != test.each {
					t.Errorf("step %s has a timeout of %s, want %s", name, got, test.each)
				}
			}
			if job.Limits.Timeout != test.together {
				t.Errorf("the steps have %s together, want %s", job.Limits.Timeout, test.together)
			}
			if err := job.Pipeline.FitsInAToken("default", time.Hour, time.Hour); (err == nil) != test.fitsInOneHour {
				t.Errorf("the pipeline of the job fits = %v, want %v: %v", err == nil, test.fitsInOneHour, err)
			}
		})
	}
}
