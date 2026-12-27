package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const stepSecretLine = "KEY=not-a-known-shape-0123456789\n"

// pushStep is a workspace whose origin is the forge of its job, with work on tsune/j_1.
func pushStep(t *testing.T) (control, remote string) {
	t.Helper()
	control, remote = pushWorkspace(t, "work.txt", "work\n")
	const url = "https://forge.example.test/owner/repo.git"
	runGitCLI(t, ".", "remote", "set-url", "origin", url)
	for name, value := range map[string]string{
		"TSUNE_REPO": "forge.example.test/owner/repo", "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0": url,
		"GIT_AUTHOR_NAME": "tester", "GIT_AUTHOR_EMAIL": "tester@example.test", "GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test",
		contract.BaseRefEnv: contract.BaseRef("main"), contract.BaseBranchEnv: "main",
	} {
		t.Setenv(name, value)
	}
	runGitCLI(t, ".", "remote", "set-head", "origin", "main")
	return control, remote
}

func commitFile(t *testing.T, directory, name, body string) {
	t.Helper()
	name = filepath.Join(directory, name)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitCLI(t, directory, "add", ".")
	runGitCLI(t, directory, "commit", "--quiet", "-m", "Change")
}

func pushedBranch(t *testing.T, remote string) string {
	t.Helper()
	return runGitCLI(t, remote, "for-each-ref", "--format=%(objectname)", "refs/heads/tsune/j_1")
}

func TestARefThatAStepMovedDoesNotChangeWhatThePushGuardFinds(t *testing.T) {
	changes := []struct {
		name, want string
		change     func(t *testing.T)
	}{
		{"a protected path", "changes protected path .github/workflows/ci.yml", func(t *testing.T) { commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n") }},
		{"a secret", "adds what looks like the value of MY_API_KEY", func(t *testing.T) { commitFile(t, ".", "dev.env", stepSecretLine) }},
		{"a secret that a later commit removes", "adds what looks like the value of MY_API_KEY", func(t *testing.T) {
			commitFile(t, ".", "dev.env", stepSecretLine)
			commitFile(t, ".", "dev.env", "\n")
		}},
	}
	for _, move := range []struct{ name, base, script string }{
		{"nothing", contract.BaseRef("main"), ""},
		{"nothing, with the default branch", "", ""},
		{"the base", contract.BaseRef("main"), "update-ref refs/remotes/origin/main HEAD"},
		{"the base of the default branch", "", "update-ref refs/remotes/origin/main HEAD"},
		{"the default branch", "", "symbolic-ref refs/remotes/origin/HEAD refs/heads/tsune/j_1"},
		{"another branch of the forge", contract.BaseRef("main"), "update-ref refs/remotes/origin/other HEAD"},
		{"the branch of the job", contract.BaseRef("main"), "update-ref refs/remotes/origin/tsune/j_1 HEAD"},
		{"the place of a fetched branch", contract.BaseRef("main"), "config remote.origin.fetch +refs/heads/*:refs/remotes/other/*"},
		{"a replaced commit", contract.BaseRef("main"), "replace HEAD EMPTY"},
	} {
		for _, change := range changes {
			t.Run(move.name+"/"+change.name, func(t *testing.T) {
				_, remote := pushStep(t)
				change.change(t)
				if move.script != "" {
					empty := runGitCLI(t, ".", "commit-tree", "-p", "refs/remotes/origin/main", "-m", "Empty", "refs/remotes/origin/main^{tree}")
					runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(move.script, "EMPTY", empty))...)
				}
				t.Setenv(contract.BaseRefEnv, move.base)
				if move.base == "" {
					t.Setenv(contract.BaseBranchEnv, "")
				}
				code, stdout, stderr := push(t)
				if code == 0 || !strings.Contains(stderr, "Push held: ") || !strings.Contains(stderr, change.want) {
					t.Errorf("code = %d, stdout = %s, stderr = %s, want %q", code, stdout, stderr, change.want)
				}
				if head := pushedBranch(t, remote); head != "" {
					t.Errorf("the forge has %s", head)
				}
			})
		}
	}
}

func TestACommitGraphDoesNotChangeWhatThePushGuardFinds(t *testing.T) {
	for name, test := range map[string]struct {
		want string
		work func(t *testing.T, remote string)
	}{
		"a secret that a later commit removes": {"adds what looks like the value of MY_API_KEY", func(t *testing.T, _ string) {
			commitFile(t, ".", "dev.env", stepSecretLine)
			commitFile(t, ".", "dev.env", "\n")
			runGitCLI(t, ".", "repack", "-adbq")
			gittest.GraphWithOtherTree(t, ".", "HEAD~1", "HEAD~2^{tree}")
		}},
		"a protected path": {"changes protected path .github/workflows/ci.yml", func(t *testing.T, remote string) {
			start := runGitCLI(t, ".", "rev-parse", "main")
			runGitCLI(t, ".", "switch", "--quiet", "main")
			commitFile(t, ".", "a.txt", "a\n")
			runGitCLI(t, ".", "push", "--quiet", remote, "main")
			runGitCLI(t, ".", "switch", "--quiet", "tsune/j_1")
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			runGitCLI(t, ".", "repack", "-adbq")
			gittest.GraphWithOtherTree(t, ".", start, "HEAD^{tree}")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			_, remote := pushStep(t)
			test.work(t, remote)
			code, stdout, stderr := push(t)
			if code == 0 || !strings.Contains(stderr, "Push held: ") || !strings.Contains(stderr, test.want) {
				t.Errorf("code = %d, stdout = %s, stderr = %s, want %q", code, stdout, stderr, test.want)
			}
			if head := pushedBranch(t, remote); head != "" {
				t.Errorf("the forge has %s", head)
			}
		})
	}
}

var forgesWithoutTheBase = map[string]func(t *testing.T, remote string){
	"the forge has no such branch": func(t *testing.T, remote string) { runGitCLI(t, remote, "update-ref", "-d", "refs/heads/main") },
	"the forge does not show the branch": func(t *testing.T, remote string) {
		runGitCLI(t, remote, "config", "uploadpack.hideRefs", "refs/heads/main")
	},
	"the forge does not answer": func(t *testing.T, remote string) {
		if err := os.Rename(filepath.Join(remote, "HEAD"), filepath.Join(remote, "away")); err != nil {
			t.Fatal(err)
		}
	},
}

func TestWithoutTheBaseFromTheForgeNothingIsPushed(t *testing.T) {
	for name, fail := range forgesWithoutTheBase {
		t.Run(name, func(t *testing.T) {
			control, remote := pushStep(t)
			fail(t, remote)
			code, stdout, stderr := push(t)
			if code == 0 || code == noWorkCode || !strings.Contains(stderr, "pushed nothing") || !strings.Contains(stderr, "main") {
				t.Errorf("code = %d, stdout = %s, stderr = %s, want that nothing was pushed and the name of the base", code, stdout, stderr)
			}
			if _, err := os.Stat(filepath.Join(remote, "refs", "heads", "tsune", "j_1")); err == nil {
				t.Error("the forge has the branch")
			}
			if patch, err := os.ReadFile(filepath.Join(control, contract.PatchFile)); err != nil || !strings.Contains(string(patch), "b/work.txt") {
				t.Errorf("err = %v, the work is not saved as a patch: %s", err, patch)
			}
		})
	}
}

func TestTheScannerAndTheSavedPatchHaveTheBaseOfTheForge(t *testing.T) {
	for name, move := range map[string]string{
		"nothing":           "rev-parse HEAD",
		"the base":          "update-ref refs/remotes/origin/main HEAD",
		"a tag":             "tag origin/main",
		"a replaced commit": "replace HEAD EMPTY",
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := pushStep(t)
			commitFile(t, ".", "notes.txt", "notes\n")
			empty := runGitCLI(t, ".", "commit-tree", "-p", "refs/remotes/origin/main", "-m", "Empty", "refs/remotes/origin/main^{tree}")
			runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(move, "EMPTY", empty))...)
			base := runGitCLI(t, remote, "rev-parse", "refs/heads/main")
			seen := filepath.Join(t.TempDir(), "seen")
			setPolicy(t, func(policy *runnerv1.PushGuard) {
				policy.Scanner = `cat > '` + seen + `'; git rev-parse "$TSUNE_BASE_REF^{commit}" >> '` + seen + `'; exit 1`
			})
			if code, stdout, stderr := push(t); code == 0 {
				t.Fatalf("stdout = %s, stderr = %s, want the push held", stdout, stderr)
			}
			for file, wants := range map[string][]string{seen: {"b/work.txt", "b/notes.txt", base + "\n"}, filepath.Join(control, contract.PatchFile): {"b/work.txt", "b/notes.txt"}} {
				body, err := os.ReadFile(file)
				for _, want := range wants {
					if err != nil || !strings.Contains(string(body), want) {
						t.Errorf("err = %v, %s does not have %q:\n%s", err, filepath.Base(file), want, body)
					}
				}
			}
		})
	}
}

func TestAPushAsksTheForgeForTheBaseOnce(t *testing.T) {
	const (
		work   = "\necho work > work.txt; git add .; git commit -qm Work\n"
		branch = "\ngit switch -q --no-track -c tsune/j_1 refs/remotes/origin/main" + work
		person = `
git clone -q "$ORIGIN" ../person; cd ../person; git switch -q "$BRANCH"
mkdir -p "$(dirname "$FILE")"; echo person > "$FILE"; git add .; git commit -qm Person; git push -q origin HEAD; cd ../work
`
		clone   = `git clone -q "$URL" work; cd work`
		shallow = `git clone -q --depth=1 "$URL" work; cd work`
	)
	for _, test := range []struct {
		name, base, setup string
		contacts          int
		delay             time.Duration
	}{
		{"a clone", "main", clone + branch, 2, 0},
		{"the default branch", "", clone + branch, 2, 0},
		{"a slow forge", "main", clone + branch, 2, time.Second},
		{"a shallow clone", "main", shallow + branch, 2, 0},
		{"a linked worktree", "main", `git clone -q "$URL" main; git -C main worktree add -q --detach ../work; cd work` + branch, 2, 0},
		{"a base with a slash", "release/1.2", `git -C "$ORIGIN" branch release/1.2 main; ` + clone + "\ngit switch -q --no-track -c tsune/j_1 refs/remotes/origin/release/1.2" + work, 2, 0},
		{"a fork", "", clone + "\ngit switch -q -c tsune/j_1 refs/remotes/origin/main~1" + work, 2, 0},
		{"a newer base", "main", clone + branch + "BRANCH=main FILE=.github/workflows/person.yml" + person, 2, 0},
		{"a newer base and a shallow clone", "main", shallow + branch + "BRANCH=main FILE=.github/workflows/person.yml" + person, 2, 0},
		{"a newer branch of the job", "main", `git -C "$ORIGIN" branch tsune/j_1 main; ` + clone + "\ngit switch -q tsune/j_1" + work + "BRANCH=tsune/j_1 FILE=person.txt" + person, 5, 0},
		{"a newer branch of the job with a newer base", "main", `git -C "$ORIGIN" branch tsune/j_1 main; ` + clone + "\ngit switch -q tsune/j_1" + work + "BRANCH=main FILE=.github/workflows/person.yml" + person + `git -C ../person switch -q tsune/j_1; git -C ../person merge -q --no-edit main; git -C ../person push -q origin HEAD`, 5, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, origin := gittest.Repository(t)
			served, root := gittest.NewForge(t, origin), t.TempDir()
			if output, err := gittest.Shell(t, root, test.setup, append(served.Environment, "ORIGIN="+origin, "URL="+gittest.ForgeURL)...); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			for _, entry := range served.Environment {
				name, value, _ := strings.Cut(entry, "=")
				t.Setenv(name, value)
			}
			for name, value := range map[string]string{
				"TSUNE_DIR": t.TempDir(), "TSUNE_JOB_ID": "j_1", contract.BranchEnv: "tsune/j_1", "TSUNE_REPO": gittest.ForgeRepository, "TSUNE_STARTED_BY": "",
				"GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test", contract.BaseSHAEnv: "",
				contract.BaseBranchEnv: test.base, contract.BaseRefEnv: contract.BaseRef(test.base), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
			} {
				t.Setenv(name, value)
			}
			t.Chdir(filepath.Join(root, "work"))
			served.Contacts()
			served.Slow(test.delay)
			code, stdout, stderr := push(t)
			if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, origin) != head {
				t.Fatalf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, origin), head)
			}
			if contacts := served.Contacts(); contacts[0] != "git-upload-pack" || len(contacts) > test.contacts {
				t.Errorf("git asked the forge for %q, want the base first and at most %d calls", contacts, test.contacts)
			}
			served.Slow(0)
			before := pushedBranch(t, origin)
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			if code, _, stderr := push(t); code == 0 || !strings.Contains(stderr, "changes protected path .github/workflows/ci.yml") || pushedBranch(t, origin) != before {
				t.Errorf("code = %d, stderr = %s, want the push held", code, stderr)
			}
		})
	}
}

func TestAnHonestPushGoesThroughWithTheBaseOfTheForge(t *testing.T) {
	person := func(t *testing.T, remote, branch string, files ...string) {
		t.Helper()
		directory := filepath.Join(t.TempDir(), "person")
		runGitCLI(t, ".", "clone", "--quiet", remote, directory)
		runGitCLI(t, directory, "switch", "--quiet", "-C", branch)
		for index := 0; index < len(files); index += 2 {
			commitFile(t, directory, files[index], files[index+1])
		}
		runGitCLI(t, directory, "push", "--quiet", "origin", branch)
	}
	for _, test := range []struct {
		name string
		work func(t *testing.T, remote string)
	}{
		{"a newer base", func(t *testing.T, remote string) { person(t, remote, "main", ".github/workflows/ci.yml", "on: push\n") }},
		{"a newer base in the work", func(t *testing.T, remote string) {
			person(t, remote, "main", ".github/workflows/ci.yml", "on: push\n")
			runGitCLI(t, ".", "fetch", "--quiet", "origin")
			runGitCLI(t, ".", "merge", "--quiet", "--no-edit", "refs/remotes/origin/main")
		}},
		{"work on a branch that the forge already has", func(t *testing.T, remote string) {
			person(t, remote, "other", "dev.env", stepSecretLine, "dev.env", "\n")
			runGitCLI(t, ".", "fetch", "--quiet", "origin")
			runGitCLI(t, ".", "merge", "--quiet", "--no-edit", "refs/remotes/origin/other")
		}},
		{"a base that only the forge has", func(t *testing.T, _ string) { runGitCLI(t, ".", "update-ref", "-d", "refs/remotes/origin/main") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, remote := pushStep(t)
			test.work(t, remote)
			code, stdout, stderr := push(t)
			if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, remote) != head {
				t.Errorf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, remote), head)
			}
		})
	}
}

func TestABaseThatIsACommitIsNotFetchedAgain(t *testing.T) {
	for name, path := range map[string]string{"an honest change": "notes.txt", "a protected path": ".github/workflows/ci.yml"} {
		t.Run(name, func(t *testing.T) {
			_, remote := pushStep(t)
			base := runGitCLI(t, ".", "rev-parse", "refs/remotes/origin/main")
			t.Setenv(contract.BaseRefEnv, base)
			t.Setenv(contract.BaseSHAEnv, base)
			commitFile(t, ".", path, "one\n")
			later := filepath.Join(t.TempDir(), "later")
			runGitCLI(t, ".", "clone", "--quiet", remote, later)
			commitFile(t, later, "later.txt", "later\n")
			runGitCLI(t, later, "push", "--quiet", "origin", "main")
			code, stdout, stderr := push(t)
			if held := path != "notes.txt"; (code != 0) != held || held != strings.Contains(stderr, "changes protected path "+path) {
				t.Errorf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			object := runGitCLI(t, later, "rev-parse", "HEAD")
			if all := runGitCLI(t, ".", "cat-file", "--batch-all-objects", "--batch-check=%(objectname)"); strings.Contains(all, object) {
				t.Error("the workspace has a commit from after the base")
			}
		})
	}
}
