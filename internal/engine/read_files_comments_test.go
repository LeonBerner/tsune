package engine_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

var codeInMarkdown = regexp.MustCompile("`[^`\r\n]+`")

const longestCode = 100

// hasNoEffect allows a text of a repository only inside code, because this text goes into Markdown.
func hasNoEffect(t *testing.T, text string) {
	t.Helper()
	inCode := false
	for _, code := range codeInMarkdown.FindAllString(text, -1) {
		inCode = inCode || strings.Contains(code, "octocat")
		if utf8.RuneCountInString(code) > longestCode {
			t.Errorf("the text has a name of %d characters: %s", utf8.RuneCountInString(code), code[:longestCode])
		}
	}
	if !inCode {
		t.Errorf("the text is %q, and it must show the name as code", text)
	}
	outside := codeInMarkdown.ReplaceAllString(text, "")
	for _, live := range []string{"octocat", "![", "evil", "`"} {
		if strings.Contains(outside, live) {
			t.Errorf("the text is %q, and outside of code it has %q", text, live)
			return
		}
	}
}

func hostileNames() map[string]string {
	const effect = "@octocat ![x](evil.example)"
	return map[string]string{
		"a mention and a picture": effect,
		"a backtick":              "` " + effect,
		"two backticks":           "``" + effect + "`` " + effect,
		"a line break":            "a\n\n" + effect + "\n\n" + effect,
		"a very long name":        strings.Repeat(effect+" ", 30),
	}
}

func TestATextOfARepositoryHasNoEffectInAComment(t *testing.T) {
	agent := agentText("codex", "The work.")
	readsLink := func(path func(string) string) func(string) (map[string]string, func(*forgetest.Forge)) {
		return func(name string) (map[string]string, func(*forgetest.Forge)) {
			return map[string]string{path(name): "../secret"}, func(fake *forgetest.Forge) {
				fake.SetMode("owner/repo", firstCommit, ".tsune/"+path(name), forgetest.ModeLink)
			}
		}
	}
	joins := func(files func(name string) map[string]string) func(string) (map[string]string, func(*forgetest.Forge)) {
		return func(name string) (map[string]string, func(*forgetest.Forge)) {
			return files(name), func(*forgetest.Forge) {}
		}
	}
	for place, has := range map[string]func(string) (map[string]string, func(*forgetest.Forge)){
		"the agent of a step": joins(func(name string) map[string]string {
			return map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: " + strconv.Quote(name) + "}")}
		}),
		"the skill of a step": joins(func(name string) map[string]string {
			return map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: implement, skills: [" + strconv.Quote(name) + "]}")}
		}),
		"the name of a step": joins(func(name string) map[string]string {
			return map[string]string{repositoryPipeline: repositorySteps("{name: " + strconv.Quote(name) + ", agent: implement}")}
		}),
		"a key of a pipeline": joins(func(name string) map[string]string {
			return map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: implement, " + strconv.Quote(name) + ": 1}")}
		}),
		"a file in a skill": joins(func(name string) map[string]string {
			return map[string]string{
				repositoryPipeline:               repositorySteps("{name: build, agent: implement, skills: [testing]}"),
				"skills/testing/SKILL.md":        skillText("Tests."),
				"skills/testing/" + name + ".md": strings.Repeat("a", 64<<10),
			}
		}),
		"an agent that is a link": readsLink(func(name string) string { return "agents/" + name + ".md" }),
		"a skill that is a link":  readsLink(func(name string) string { return "skills/" + name }),
	} {
		for how, name := range hostileNames() {
			t.Run(place+", "+how, func(t *testing.T) {
				e, fake := forgeEngine(t, workPipeline)
				linear := &recordingTracker{name: "linear"}
				withTrackers(e, linear, &recordingTracker{name: "github"})
				files, change := has(name)
				if len(files) == 1 {
					files["agents/unused.md"] = agent
				}
				pushes(fake, "owner/repo", firstCommit, files)
				change(fake)
				issue := newJob(t, e, record.NewJob{Source: "github", IssueNumber: 3, SourceKey: "github:comment:1"})
				tracked := trackerJob(t, e, "linear", "issue-1")
				queueRuns(t, e)
				for _, job := range []record.Job{issue, tracked} {
					if got := reloaded(t, e, job); got.State != jobs.Failed {
						t.Fatalf("the job is %s, want it failed", got.State)
					}
				}
				deliver(t, e)
				posted, told := fake.Comments(), linear.made()
				if len(posted) != 2 || posted[1].Number != 3 || len(told) == 0 || told[len(told)-1].method != "fail" {
					t.Fatalf("comments = %+v, the tracker got %+v, want the reason in both", posted, told)
				}
				hasNoEffect(t, posted[1].Body)
				hasNoEffect(t, told[len(told)-1].text)
			})
		}
	}
}

func TestAShortenedReasonOnATrackerKeepsItsCodeClosed(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	linear := &recordingTracker{name: "linear"}
	withTrackers(e, linear)
	shortened := 0
	for length := 1; length <= 60; length++ {
		steps := []string{"{name: " + strings.Repeat("s", length) + ", agent: " + strconv.Quote("@octocat ![x](evil.example) and more") + "}"}
		for step := range 9 {
			steps = append(steps, fmt.Sprintf("{name: step-%d, agent: %q}", step, "@octocat ![x](evil.example) and more"))
		}
		pushes(fake, "owner/repo", firstCommit, map[string]string{repositoryPipeline: repositorySteps(steps...)})
		trackerJob(t, e, "linear", fmt.Sprintf("issue-%d", length))
		queueRuns(t, e)
		deliver(t, e)
		told := linear.made()
		reason := told[len(told)-1]
		if reason.method != "fail" {
			t.Fatalf("the tracker got %+v, want the reason", reason)
		}
		if strings.HasSuffix(reason.text, "…") {
			shortened++
		}
		hasNoEffect(t, reason.text)
	}
	if shortened == 0 {
		t.Error("no reason was long enough to be shortened")
	}
}

func TestANoteShowsATextOfARepositoryOnlyAsCode(t *testing.T) {
	for how, name := range hostileNames() {
		t.Run(how, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, map[string]string{
				"pipelines/" + name + ".yaml": repositorySteps("{name: build, agent: implement}"),
				"agents/unused.md":            "---\n" + strconv.Quote(name) + ": 1\n---\nWork.\n",
			})
			newJob(t, e, record.NewJob{Source: "github", IssueNumber: 3, SourceKey: "github:comment:1"})
			run := startsAt(t, e, "")
			if len(run.Notes) != 2 {
				t.Fatalf("notes = %q, want one for each file", run.Notes)
			}
			hasNoEffect(t, strings.Join(run.Notes, " "))
			for _, note := range run.Notes {
				if strings.ContainsAny(note, "\r\n\x1b") {
					t.Errorf("the note %q is more than one line", note)
				}
			}
			deliver(t, e)
			for _, comment := range fake.Comments() {
				if strings.Contains(comment.Body, "octocat") {
					t.Errorf("a note is in the comment %q", comment.Body)
				}
			}
		})
	}
}
