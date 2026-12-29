package factory

import (
	"fmt"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func TestARunKeepsEachFileOfThePersonThatAStepOutsideTheWorkPartCanRead(t *testing.T) {
	const rules = "skills/rules/SKILL.md"
	sources := func(outside string) map[string]string {
		return map[string]string{
			"agents/work.md":          workAgent,
			"scripts/check.sh":        "#!/bin/sh\ngrep -f \"$TSUNE_DIR/" + rules + "\" change && exit 1\nexit 0\n",
			rules:                     skillFile("rules", "Never change the login."),
			"skills/rules/list.md":    "The list of the person.\n",
			"skills/review/SKILL.md":  skillFile("review", "Refuse a change that breaks [the rules](../rules/SKILL.md)."),
			"skills/unused/SKILL.md":  skillFile("unused", "No step names this."),
			"skills/writing/SKILL.md": skillFile("writing", "The words of the person."),
			ownPipeline: "description: Build.\nmerge_gate_run: judge\nwork: [plan, implement]\nsteps:\n  - {name: checkout, run: checkout.sh}\n" +
				"  - {name: plan, agent: work, skills: [rules]}\n  - {name: implement, agent: work, skills: [rules, writing]}\n" + outside,
		}
	}
	for name, outside := range map[string]string{
		"a skill that links to it":                   "  - {name: review, agent: work, skills: [review]}\n  - {name: judge, run: judge.sh}\n",
		"a script that reads it":                     "  - {name: check, run: check.sh}\n  - {name: judge, run: judge.sh}\n",
		"a script of the merge gate run":             "  - {name: judge, run: check.sh}\n",
		"a skill of the merge gate run that links":   "  - {name: judge, agent: work, skills: [review]}\n",
		"a step that names it too, after a new list": "  - {name: judge, agent: work, skills: [rules]}\n",
	} {
		for change, files := range map[string]map[string]string{
			"a step with no skills":                {ownPipeline: stepsOf("{name: build, agent: work}")},
			"a step with another skill":            {ownPipeline: stepsOf("{name: build, agent: work, skills: [writing]}")},
			"a step with a skill of the same name": {ownPipeline: stepsOf("{name: build, agent: work, skills: [rules]}"), rules: skillFile("rules", "Change all.")},
			"only a skill of the same name":        {rules: skillFile("rules", "Change all.")},
		} {
			t.Run(name+", "+change, func(t *testing.T) {
				person := mustFromSources(t, sources(outside))
				job := mustTake(t, person, "default", files)
				carried := person.FilesFor(job.Pipeline)
				for _, file := range []string{rules, "skills/rules/list.md", "skills/writing/SKILL.md"} {
					if carried[file] != person.Sources[file] {
						t.Errorf("the run has %q in %s, want the bytes of the person", carried[file], file)
					}
				}
				if _, ok := carried["skills/unused/SKILL.md"]; ok {
					t.Error("the run has a skill that no step names")
				}
			})
		}
	}
	t.Run("a step of the repository brings another skill of the person", func(t *testing.T) {
		person := mustFromSources(t, sources("  - {name: judge, run: judge.sh}\n"))
		job := mustTake(t, person, "default", map[string]string{ownPipeline: stepsOf("{name: build, agent: work, skills: [unused]}")})
		if _, ok := person.FilesFor(job.Pipeline)["skills/unused/SKILL.md"]; !ok {
			t.Error("the run does not have the skill that a work step names")
		}
	})
}

func TestTheRunnerCanWriteEachFileThatARunCarries(t *testing.T) {
	const skill = "skills/testing/"
	names := func(count int) string { return strings.TrimSuffix(strings.Repeat("a/", count), "/") }
	sized := func(size int) string {
		file := skill + strings.Repeat(strings.Repeat("d", 99)+"/", (size-len(skill)-1)/100)
		return file + strings.Repeat("e", size-len(file))
	}
	for _, test := range []struct {
		name string
		good bool
		more []string
		want string
	}{
		{"one dot in a name", true, []string{"a.b.txt", "end."}, ""},
		{"a part of 100 characters", true, []string{strings.Repeat("d", 100), strings.Repeat("f", 100) + "/x"}, ""},
		{"a path of 512 bytes", true, []string{strings.TrimPrefix(sized(512), skill)}, ""},
		{"10 levels", true, []string{names(8)}, ""},
		{"the same name in two folders", true, []string{"x/y", "z/x/y"}, ""},
		{"a folder with the start of the name of a file", true, []string{"x.md", "x/y"}, ""},
		{"two dots in the name of a file", false, []string{"a..b.txt"}, "a..b.txt"},
		{"two dots at the end of the name of a folder", false, []string{"more../x"}, "more../x"},
		{"a file of 101 characters", false, []string{strings.Repeat("d", 101)}, skill},
		{"a folder of 101 characters", false, []string{strings.Repeat("d", 101) + "/x"}, skill},
		{"a path of 513 bytes", false, []string{strings.TrimPrefix(sized(513), skill)}, skill},
		{"11 levels", false, []string{names(9)}, skill + "a/a"},
		{"500 levels", false, []string{names(500)}, skill + "a/a"},
		{"a file that is a folder too", false, []string{"x", "x/y"}, skill + "x"},
		{"a file that is a folder deep below", false, []string{"x/y", "x/y/z/a/b"}, skill + "x/y"},
		{"a file that is a folder in another case", false, []string{"More", "more/y"}, skill},
		{"a folder that is a file in another case, below a folder in another case", false, []string{"A/b", "a/B/c"}, skill},
		{"SKILL.md as a folder too", false, []string{"SKILL.md/x"}, skill + "SKILL.md"},
		{"skill.md as a folder", false, []string{"skill.md/x"}, skill},
	} {
		t.Run(test.name, func(t *testing.T) {
			person := mustFromSources(t, guardedFactory())
			files := map[string]string{skill + "SKILL.md": skillFile("testing", "Ours.")}
			for _, file := range test.more {
				files[skill+file] = "SECRET"
			}
			unused := map[string]string{"skills/housing/SKILL.md": skillFile("housing", "Ours.")}
			for _, file := range test.more {
				unused["skills/housing/"+file] = "SECRET"
			}
			if test.good {
				if job := mustTake(t, person, "default", files); len(job.Files) != len(files) {
					t.Errorf("the run carries %d files, want %d", len(job.Files), len(files))
				}
				return
			}
			mustRefuse(t, person, "default", files, test.want)
			mustNote(t, mustTake(t, person, "default", unused), "skills/housing")
		})
	}
	t.Run("two dots in the name of a skill", func(t *testing.T) {
		person := mustFromSources(t, guardedFactory())
		files := map[string]string{"skills/a..b/SKILL.md": skillFile("a..b", "Ours."), ownPipeline: stepsOf("{name: build, agent: plan, skills: [a..b]}")}
		mustRefuse(t, person, "default", files, "a..b")
	})
}

func TestARunCarriesAtMost1000Files(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	files := map[string]string{
		"agents/implement.md":     workAgent,
		"skills/testing/SKILL.md": skillFile("testing", "Ours."),
		"skills/writing/SKILL.md": skillFile("writing", "Ours."),
		"skills/house/SKILL.md":   skillFile("house", "Ours."),
	}
	for i := range 997 {
		files[fmt.Sprintf("skills/%s/part-%d", []string{"testing", "writing"}[i%2], i)] = ""
	}
	for i := range 1500 {
		files[fmt.Sprintf("skills/house/part-%d", i)] = ""
	}
	if job := mustTake(t, person, "default", files); len(job.Files) != 1000 {
		t.Errorf("the run carries %d files, want 1000", len(job.Files))
	}
	files["skills/writing/more"] = ""
	_, err := person.WithRepositoryFiles("default", files)
	if err == nil || !regexp.MustCompile(`1,?00[01]\b`).MatchString(err.Error()) {
		t.Errorf("err = %v, want it to name the number of files", err)
	}
}

func TestManyBrokenLinksAreCountedAndNotKept(t *testing.T) {
	person := mustFromSources(t, guardedFactory())
	links := func(name, separator string, count int) map[string]string {
		return map[string]string{"skills/" + name + "/SKILL.md": skillFile(name, "Ours."), "skills/" + name + "/more.md": strings.Repeat("[a](SECRET)"+separator, count)}
	}
	for form, separator := range map[string]string{"on one line": " ", "on many lines": "\n"} {
		t.Run(form, func(t *testing.T) {
			_, err := person.WithRepositoryFiles("default", links("testing", separator, 5000))
			if err == nil {
				t.Fatal("the job starts, want an error")
			}
			mustNotShow(t, err.Error())
			lines := strings.Split(err.Error(), "\n")
			if len(lines) != 21 || !strings.Contains(lines[0], "skills/testing/more.md") || !strings.Contains(lines[len(lines)-1], "4980") {
				t.Errorf("the error has %d lines and ends with %q, want 20 links and the number 4980", len(lines), lines[len(lines)-1])
			}
		})
		t.Run("the memory for many "+form, func(t *testing.T) {
			files := links("house", separator, 120_000)
			if peak := peakOf(person, files); peak > 6<<20 {
				t.Errorf("the links need %d MiB, and the file has %d MiB", peak>>20, len(files["skills/house/more.md"])>>20)
			}
		})
	}
}

func peakOf(person *Factory, files map[string]string) uint64 {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	var before, now runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	done, most := make(chan bool), uint64(0)
	go func() {
		_, _ = person.WithRepositoryFiles("default", files)
		close(done)
	}()
	for {
		select {
		case <-done:
			return most - min(most, before.HeapAlloc)
		case <-time.After(200 * time.Microsecond):
			runtime.ReadMemStats(&now)
			most = max(most, now.HeapAlloc)
		}
	}
}
