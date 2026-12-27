package examples

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forgeauth"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestAScriptGivesTheTokenOnlyToGitThatNeedsIt(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	variables := append(slices.Clone(forgeauth.TokenVariables), forgeauth.AgentTokenEnv, forgeauth.ReadTokenVariable(0), forgeauth.ReadTokenVariable(3), forgeauth.ReadTokenVariable(12))
	otherBytes := []string{"LC_ALL=en_US.UTF-8", forgeauth.ReadTokenVariable(3) + "=fixture-token\xff"}
	for _, test := range []struct {
		script, name string
		environment  func(head string) []string
		runs         []string
	}{
		{"check.sh", "a check that fails", func(string) []string { return []string{"CHECK_STATUS=1"} }, []string{"diff"}},
		{"checkout.sh", "the base branch", func(string) []string { return []string{"TSUNE_BASE_BRANCH=main"} }, []string{"fetch", "switch"}},
		{"checkout.sh", "the head of a pull request", func(head string) []string { return []string{"TSUNE_HEAD_SHA=" + head} }, []string{"cat-file", "switch"}},
		{"checkout.sh", "the start of a forked job", func(head string) []string { return []string{"TSUNE_START_SHA=" + head} }, []string{"cat-file", "switch"}},
		{"check.sh", "a token with other bytes", func(string) []string { return append(otherBytes, "CHECK_STATUS=1") }, []string{"diff"}},
		{"checkout.sh", "a token with other bytes", func(head string) []string { return append(otherBytes, "TSUNE_HEAD_SHA="+head) }, []string{"cat-file"}},
	} {
		t.Run(test.script+"/"+test.name, func(t *testing.T) {
			origin, work := scriptRepository(t)
			gitIn(t, work, "commit", "--quiet", "--allow-empty", "-m", "Work")
			control, programs, notes := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "git")
			if err := os.WriteFile(filepath.Join(control, "checks.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			wrapper := "#!/bin/sh\ntoken=without\n"
			environment := []string{"TSUNE_DIR=" + control, "TSUNE_BRANCH=tsune/j_1", "TSUNE_BASE_REF=" + contract.BaseRef("main")}
			for _, name := range variables {
				wrapper += "[ -z \"${" + name + ":-}\" ] || token=with\n"
				environment = append(environment, name+"=fixture-token")
			}
			wrapper += "echo \"$token $1\" >> '" + notes + "'\nexec '" + git + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(programs, "git"), []byte(wrapper), 0o700); err != nil {
				t.Fatal(err)
			}
			if test.environment != nil {
				environment = append(environment, test.environment(gitIn(t, origin, "rev-parse", "refs/heads/main"))...)
			}
			directory := work
			if test.script == "checkout.sh" {
				directory = t.TempDir()
			}
			t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
			runScript(t, test.script, directory, origin, environment...)
			body, err := os.ReadFile(notes)
			if err != nil {
				t.Fatal(err)
			}
			calls := strings.Split(strings.TrimSpace(string(body)), "\n")
			for _, want := range test.runs {
				if !slices.ContainsFunc(calls, func(call string) bool { return strings.HasSuffix(call, " "+want) }) {
					t.Errorf("the script ran no git %s: %q", want, calls)
				}
			}
			for _, call := range calls {
				// git switch can download the LFS files of a private repository.
				if held, name, _ := strings.Cut(call, " "); held == "with" && !slices.Contains([]string{"clone", "fetch", "switch"}, name) {
					t.Errorf("git %s got a token", name)
				}
			}
		})
	}
}

func TestCheckoutGetsTheFilesThatAWarmPartialCloneDoesNotHave(t *testing.T) {
	_, origin := gittest.Repository(t)
	directory := gittest.PartialClone(t, origin)
	served := gittest.NewForge(t, origin)
	head, err := gittest.Shell(t, t.TempDir(), `git clone -q "$ORIGIN" .; echo later > later.txt; git add .; git commit -qm Later; git push -q origin main; git rev-parse HEAD`, "ORIGIN="+origin)
	if err != nil {
		t.Fatalf("%v\n%s", err, head)
	}
	head = strings.TrimSpace(head)
	gitIn(t, directory, "remote", "set-url", "origin", gittest.ForgeURL)
	for name, environment := range map[string][]string{
		"the base branch":            {"TSUNE_BASE_BRANCH=main"},
		"the head of a pull request": {"TSUNE_HEAD_SHA=" + head},
		"the start of a forked job":  {"TSUNE_START_SHA=" + head},
	} {
		t.Run(name, func(t *testing.T) {
			work := filepath.Join(t.TempDir(), "work")
			if output, err := exec.Command("cp", "-R", directory, work).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			runScript(t, "checkout.sh", work, origin, append(append(slices.Clone(served.Environment), "TSUNE_BRANCH=tsune/j_1"), environment...)...)
			if body, err := os.ReadFile(filepath.Join(work, "later.txt")); err != nil || string(body) != "later\n" {
				t.Errorf("err = %v, later.txt = %q", err, body)
			}
		})
	}
}
