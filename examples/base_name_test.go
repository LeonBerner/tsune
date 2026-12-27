package examples

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

func gitIn(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", arguments...)
	command.Dir = directory
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=tester", "GIT_AUTHOR_EMAIL=tester@example.test", "GIT_COMMITTER_NAME=tester", "GIT_COMMITTER_EMAIL=tester@example.test")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", arguments, err, output)
	}
	return strings.TrimSpace(string(output))
}

// runScript runs a shipped script with a tsune that only notes how it was called and clones for
// a checkout.
func runScript(t *testing.T, script, directory, origin string, environment ...string) (calls string) {
	t.Helper()
	programs, notes := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	tsune := "#!/bin/sh\necho \"$*\" >> '" + notes + "'\n[ \"$1\" != checkout ] || [ -d .git ] || git clone --quiet '" + origin + "' .\n[ \"$1\" != check ] || exit \"${CHECK_STATUS:-0}\"\n"
	if err := os.WriteFile(filepath.Join(programs, "tsune"), []byte(tsune), 0o700); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs(filepath.Join("factory", "scripts", script))
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command("/bin/sh", path)
	command.Dir = directory
	command.Env = append(os.Environ(), append([]string{"PATH=" + programs + ":" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "TSUNE_DIR=" + t.TempDir()}, environment...)...)
	output, _ := command.CombinedOutput()
	body, err := os.ReadFile(notes)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Logf("%s", output)
	return string(body)
}

func TestAScriptFindsTheWorkBesideARefWithTheNameOfTheBase(t *testing.T) {
	for script, want := range map[string]string{"publish.sh": "push\n", "check.sh": "check\n", "merge-gate.sh": "agent merge-gate\n"} {
		for _, ref := range []struct{ name, kind, base string }{
			{"a tag", "refs/tags/", contract.BaseRef("main")},
			{"a tag and the default branch", "refs/tags/", ""},
			{"a branch", "refs/heads/", contract.BaseRef("main")},
			{"another ref", "refs/", contract.BaseRef("main")},
		} {
			t.Run(script+"/"+ref.name, func(t *testing.T) {
				t.Parallel()
				origin, work := scriptRepository(t)
				gitIn(t, work, "commit", "--quiet", "--allow-empty", "-m", "Work")
				for _, name := range []string{"origin/main", "origin/HEAD"} {
					gitIn(t, work, "update-ref", ref.kind+name, "HEAD")
				}
				if calls := runScript(t, script, work, origin, "TSUNE_BASE_REF="+ref.base); !strings.HasPrefix(calls, want) {
					t.Errorf("tsune got %q, want %q first", calls, want)
				}
			})
		}
	}
}

func TestCheckoutStartsFromTheBaseBranchAndNoOtherRefOfItsName(t *testing.T) {
	origin, work := scriptRepository(t)
	gitIn(t, work, "commit", "--quiet", "--allow-empty", "-m", "Not on main")
	gitIn(t, work, "tag", "origin/main")
	gitIn(t, work, "push", "--quiet", "origin", "refs/tags/origin/main")
	directory := t.TempDir()
	runScript(t, "checkout.sh", directory, origin, "TSUNE_BRANCH=tsune/j_1", "TSUNE_BASE_BRANCH=main")
	if branch := gitIn(t, directory, "branch", "--show-current"); branch != "tsune/j_1" {
		t.Fatalf("branch = %q", branch)
	}
	if head, main := gitIn(t, directory, "rev-parse", "HEAD"), gitIn(t, origin, "rev-parse", "refs/heads/main"); head != main {
		t.Errorf("the job starts from %s, want main %s", head, main)
	}
}

func scriptRepository(t *testing.T) (origin, work string) {
	t.Helper()
	root := t.TempDir()
	origin, work = filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	seed := filepath.Join(root, "seed")
	gitIn(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	gitIn(t, root, "init", "--quiet", "--initial-branch=main", seed)
	gitIn(t, seed, "commit", "--quiet", "--allow-empty", "-m", "Start")
	gitIn(t, seed, "push", "--quiet", origin, "main")
	gitIn(t, root, "clone", "--quiet", origin, work)
	return origin, work
}

func TestTheShippedFactoryNamesTheBaseInFull(t *testing.T) {
	short := regexp.MustCompile(`(^|[^/\w])origin/`)
	for _, folder := range []string{"scripts", "agents"} {
		files, err := filepath.Glob(filepath.Join("factory", folder, "*"))
		if err != nil || len(files) == 0 {
			t.Fatalf("files = %v, err = %v", files, err)
		}
		for _, file := range files {
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for number, line := range strings.Split(string(body), "\n") {
				if short.MatchString(line) {
					t.Errorf("%s:%d names a ref of origin in short: %s", file, number+1, line)
				}
			}
		}
	}
}

func TestARecipeNamesTheBaseInFull(t *testing.T) {
	short := regexp.MustCompile(`\bgit [^|]*[^/\w]origin/`)
	var files []string
	for _, pattern := range []string{"../docs/*.md", "*.md", "pipelines/*.*", "merge-policies/*.*", "factory/pipelines/*.*", "factory/prompts/*.*"} {
		found, err := filepath.Glob(pattern)
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: files = %v, err = %v", pattern, found, err)
		}
		files = append(files, found...)
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(body), "\n") {
			if short.MatchString(line) {
				t.Errorf("%s:%d names a ref of origin in short: %s", file, number+1, line)
			}
		}
	}
}
