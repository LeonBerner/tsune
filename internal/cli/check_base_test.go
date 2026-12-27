package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	stateChecks = "checks:\n  - name: state\n    command: echo ran >> \"$TSUNE_DIR/ran\"; grep -qx safe state.txt\n"
	stateFormal = "---\nname: state\ndescription: Use when changing the state.\ntool: grep\ncommand: grep -qx safe state.txt\ncovers:\n  - state.txt\nsync_commit: COMMIT\n---\nProperty: the state is safe.\n"

	noWorkCode = 3
)

func tsune(t *testing.T, arguments ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs strings.Builder
	code = Execute(t.Context(), arguments, strings.NewReader(""), &out, &errs, "test")
	return code, out.String(), errs.String()
}

func controlFile(t *testing.T, control, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(control, name))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return cmp.Or(string(body), "an empty file")
}

func writeControlFiles(t *testing.T, control string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(control, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func changeBase(t *testing.T, remote, branch string, files ...string) {
	t.Helper()
	commits, from := "", "from refs/heads/"+branch+"^0\n"
	for index := 0; index < len(files); index += 2 {
		commits += fmt.Sprintf("commit refs/heads/%s\ncommitter person <person@example.test> now\ndata 6\nChange\n%sM 100644 inline %s\ndata %d\n%s\n",
			branch, from, files[index], len(files[index+1]), files[index+1])
		from = ""
	}
	command := exec.Command("git", "fast-import", "--quiet", "--date-format=now")
	command.Dir, command.Stdin = remote, strings.NewReader(commits)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func declareChecks(t *testing.T, remote, branch string) {
	t.Helper()
	changeBase(t, remote, branch, "state.txt", "safe\n", ".tsune/checks.yaml", stateChecks,
		".tsune/verify/state/SKILL.md", strings.ReplaceAll(stateFormal, "COMMIT", runGitCLI(t, remote, "rev-parse", "refs/heads/"+branch)))
}

func commitWork(t *testing.T, directory, kind string) {
	t.Helper()
	files := map[string][2]string{
		"unsafe": {"unsafe\n", "func TestWork(t *testing.T) {\n\tt.Skip()\n}\n"},
		"safe":   {"safe\nmore\n", "func TestWork(t *testing.T) {\n}\n"},
	}[kind]
	commitFile(t, directory, "state.txt", files[0])
	commitFile(t, directory, "work_test.go", files[1])
}

func checkedStep(t *testing.T, kind string) (control, remote string) {
	t.Helper()
	const address = "https://forge.example.test/owner/repo.git"
	root := copyOf(t, madeOnce(t, "checked "+kind, func(folder string) {
		remote, work := filepath.Join(folder, "origin.git"), filepath.Join(folder, "work")
		runGitCLI(t, folder, "init", "--quiet", "--bare", "--initial-branch=main", remote)
		runGitCLI(t, folder, "init", "--quiet", "--initial-branch=main", work)
		runGitCLI(t, work, "commit", "--quiet", "--allow-empty", "-m", "Start")
		runGitCLI(t, work, "push", "--quiet", remote, "main")
		declareChecks(t, remote, "main")
		runGitCLI(t, work, "remote", "add", "origin", address)
		runGitCLI(t, work, "fetch", "--quiet", remote, "refs/heads/main:refs/remotes/origin/main")
		runGitCLI(t, work, "remote", "set-head", "origin", "main")
		runGitCLI(t, work, "switch", "--quiet", "--no-track", "-c", "tsune/j_1", "refs/remotes/origin/main")
		commitWork(t, work, kind)
	}))
	control, remote = t.TempDir(), filepath.Join(root, "origin.git")
	for name, value := range map[string]string{
		"TSUNE_DIR": control, "TSUNE_REPO": "forge.example.test/owner/repo", "GH_TOKEN": "forge-token-0123456789",
		"MY_API_KEY": "not-a-known-shape-0123456789", contract.SecretNamesEnv: "MY_API_KEY",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0": address,
		"GIT_AUTHOR_NAME": "tester", "GIT_AUTHOR_EMAIL": "tester@example.test", "GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test",
		contract.BaseSHAEnv: "", contract.BranchEnv: "tsune/j_1", contract.BaseBranchEnv: "main", contract.BaseRefEnv: contract.BaseRef("main"), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(filepath.Join(root, "work"))
	return control, remote
}

func checksRan(t *testing.T, control string) int {
	t.Helper()
	return strings.Count(controlFile(t, control, "ran"), "ran\n")
}

var workCommands = map[string][]string{"check": {"check"}, "verify": {"verify"}, "gate": {"gate", "--tripwire"}}

func requireChecked(t *testing.T, control, kind string) {
	t.Helper()
	for name, arguments := range workCommands {
		writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
		for _, file := range []string{"ran", contract.ChecksFile, contract.VerifyFile} {
			_ = os.Remove(filepath.Join(control, file))
		}
		code, stdout, stderr := tsune(t, arguments...)
		requireOutcome(t, control, name, kind, code, stdout, stderr)
	}
}

func requireOutcome(t *testing.T, control, name, kind string, code int, stdout, stderr string) {
	t.Helper()
	var right bool
	switch name + " " + kind {
	case "check unsafe":
		right = code != 0 && strings.Contains(stderr, "1 of 1 repository checks failed: state") && checksRan(t, control) == 1 &&
			strings.Contains(controlFile(t, control, contract.ChecksFile), `"result": "fail"`)
	case "check safe":
		right = code == 0 && strings.Contains(stdout, "All 1 repository checks passed") && checksRan(t, control) == 1 &&
			strings.Contains(controlFile(t, control, contract.ChecksFile), `"result": "pass"`)
	case "verify unsafe":
		right = code == 0 && strings.Contains(controlFile(t, control, contract.VerifyFile), `"result": "fail"`)
	case "verify safe":
		right = code == 0 && strings.Contains(controlFile(t, control, contract.VerifyFile), `"result": "drift"`)
	case "gate unsafe":
		right = code == 0 && strings.Contains(stdout, "human_review (high): Tripwire: ")
	case "gate safe":
		right = code == 0 && strings.Contains(stdout, "approve (low)")
	}
	if !right {
		t.Errorf("%s of %s work: code = %d, stdout = %s, stderr = %s, checks.json = %s, verify.json = %s", name, kind, code, stdout, stderr,
			controlFile(t, control, contract.ChecksFile), controlFile(t, control, contract.VerifyFile))
	}
}

func emptyCommit(t *testing.T) string {
	t.Helper()
	return runGitCLI(t, ".", "commit-tree", "-m", "Empty", runGitCLI(t, ".", "mktree"))
}

// namesOfTheBase makes each ref that git can take for origin/main, origin/HEAD or main.
const namesOfTheBase = "fetch --quiet --no-tags . +HEAD:refs/heads/main HEAD:refs/origin/main HEAD:refs/tags/origin/main HEAD:refs/heads/origin/main HEAD:refs/origin/HEAD HEAD:refs/tags/origin/HEAD HEAD:refs/heads/origin/HEAD"

var movedRefs = []struct{ name, kinds, base, script string }{
	{"nothing", "unsafe safe", "main", ""},
	{"nothing, with the default branch", "unsafe safe", "", ""},
	{"the base", "unsafe", "main", "update-ref refs/remotes/origin/main HEAD"},
	{"the base, at another commit", "unsafe", "main", "update-ref refs/remotes/origin/main EMPTY"},
	{"the base is not there", "unsafe", "main", "update-ref -d refs/remotes/origin/main"},
	{"the base of the default branch", "unsafe", "", "update-ref refs/remotes/origin/main HEAD"},
	{"the default branch", "unsafe", "", "symbolic-ref refs/remotes/origin/HEAD refs/heads/tsune/j_1"},
	{"the default branch is not there", "unsafe", "", "symbolic-ref --delete refs/remotes/origin/HEAD"},
	{"other refs with the name of the base", "unsafe", "main", namesOfTheBase},
	{"other refs with the name of the default branch", "unsafe", "", namesOfTheBase},
	{"a replaced commit", "unsafe", "main", "replace refs/remotes/origin/main EMPTY"},
	{"the place of a fetched branch", "unsafe", "main", "config remote.origin.fetch +refs/heads/tsune/j_1:refs/remotes/origin/main"},
}

func moveRef(t *testing.T, script string) {
	t.Helper()
	if script != "" {
		runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(script, "EMPTY", emptyCommit(t)))...)
	}
}

func requireBase(t *testing.T, want string) (log string) {
	t.Helper()
	code, stdout, stderr := tsune(t, "base")
	if code != 0 || stdout != want+"\n" {
		t.Errorf("code = %d, stdout = %q, stderr = %s, want %s", code, stdout, stderr, want)
	}
	return stderr
}

func TestNoRefOfTheWorkspaceDecidesWhatIsChecked(t *testing.T) {
	for _, test := range movedRefs {
		for _, kind := range strings.Fields(test.kinds) {
			t.Run(test.name+"/"+kind, func(t *testing.T) {
				control, remote := checkedStep(t, kind)
				t.Setenv(contract.BaseBranchEnv, test.base)
				t.Setenv(contract.BaseRefEnv, contract.BaseRef(test.base))
				moveRef(t, test.script)
				before := runGitCLI(t, ".", "for-each-ref")
				requireChecked(t, control, kind)
				t.Setenv(contract.BaseRefEnv, "HEAD")
				requireBase(t, runGitCLI(t, remote, "rev-parse", "refs/heads/main"))
				if after := runGitCLI(t, ".", "for-each-ref"); after != before {
					t.Errorf("the refs were\n%s\nand are\n%s", before, after)
				}
			})
		}
	}
}

func TestNoCommandTakesItsBaseFromTheVariableForAgents(t *testing.T) {
	control, remote := checkedStep(t, "unsafe")
	for _, value := range []string{"", "HEAD", "refs/heads/tsune/j_1", emptyCommit(t)} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(contract.BaseRefEnv, value)
			requireChecked(t, control, "unsafe")
		})
	}
	commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
	t.Setenv(contract.BaseRefEnv, "HEAD")
	if code, _, stderr := push(t); code == 0 || code == noWorkCode || !strings.Contains(stderr, "Push held: ") || pushedBranch(t, remote) != "" {
		t.Errorf("code = %d, stderr = %s, want the push held", code, stderr)
	}
}

func TestNoCommandTakesItsBaseFromAFlag(t *testing.T) {
	control, _ := checkedStep(t, "unsafe")
	writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
	for name, arguments := range workCommands {
		if code, _, stderr := tsune(t, append(slices.Clone(arguments), "--base", "HEAD")...); code == 0 || !strings.Contains(stderr, "unknown flag: --base") {
			t.Errorf("%s: code = %d, stderr = %s", name, code, stderr)
		}
	}
}

func servedStep(t *testing.T, base, setup string) (control, origin string, served *gittest.Forge) {
	t.Helper()
	root := copyOf(t, madeOnce(t, "served "+base+setup, func(folder string) {
		origin := filepath.Join(folder, "origin.git")
		_, made := gittest.Repository(t)
		if err := os.CopyFS(origin, os.DirFS(made)); err != nil {
			t.Fatal(err)
		}
		runGitCLI(t, origin, "branch", "release/1.2", "main")
		declareChecks(t, origin, cmp.Or(base, "main"))
		if output, err := gittest.Shell(t, folder, setup, append(gittest.NewForge(t, origin).Environment, "URL="+gittest.ForgeURL)...); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
	}))
	origin = filepath.Join(root, "origin.git")
	served = gittest.NewForge(t, origin)
	for _, entry := range served.Environment {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
	control = t.TempDir()
	for name, value := range map[string]string{
		"TSUNE_DIR": control, "TSUNE_JOB_ID": "j_1", "TSUNE_REPO": gittest.ForgeRepository, contract.StartedByEnv: "", contract.BranchEnv: "tsune/j_1",
		"GIT_AUTHOR_NAME": "tester", "GIT_AUTHOR_EMAIL": "tester@example.test", "GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test",
		contract.BaseSHAEnv: "", contract.BaseBranchEnv: base, contract.BaseRefEnv: contract.BaseRef(base), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(filepath.Join(root, "work"))
	return control, origin, served
}

const (
	cloneStep   = `git clone -q "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/main`
	shallowStep = `git clone -q --depth=1 "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/main`
)

func TestTheChecksComeFromTheBaseThatTheForgeHasNow(t *testing.T) {
	newer := func(t *testing.T, origin string) { changeBase(t, origin, "main", "person.txt", "person\n") }
	linked := func(t *testing.T, _ string) {
		runGitCLI(t, ".", "switch", "--quiet", "--detach")
		runGitCLI(t, ".", "worktree", "add", "--quiet", "../linked", "tsune/j_1")
		t.Chdir("../linked")
	}
	for _, test := range []struct {
		name, base, setup string
		later             func(t *testing.T, origin string)
	}{
		{"the default branch moved on", "", cloneStep, newer},
		{"a base that moved on and a shallow clone", "main", shallowStep, newer},
		{"a linked worktree", "main", cloneStep, linked},
		{"a base branch of the job", "release/1.2", `git clone -q "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/release/1.2`, func(*testing.T, string) {}},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, origin, served := servedStep(t, test.base, test.setup)
			commitWork(t, ".", "unsafe")
			test.later(t, origin)
			writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
			for name, arguments := range workCommands {
				code, stdout, stderr := tsune(t, arguments...)
				requireOutcome(t, control, name, "unsafe", code, stdout, stderr)
				if contacts := served.Contacts(); !slices.Equal(contacts, []string{"git-upload-pack"}) {
					t.Errorf("%s asked the forge for %q, want the base once", name, contacts)
				}
				if want := "Get " + contract.ShownRef(contract.BaseRef(test.base)) + " from the forge\n"; !strings.Contains(stdout+stderr, want) {
					t.Errorf("%s says %s, want %q", name, stdout+stderr, want)
				}
			}
		})
	}
}

func TestEachCommandAsksForTheBaseAnew(t *testing.T) {
	control, origin, served := servedStep(t, "main", cloneStep)
	commitWork(t, ".", "safe")
	for _, step := range []struct {
		name  string
		later []string
		want  string
	}{
		{"check", nil, "All 1 repository checks passed"},
		{"verify", nil, "0 failed, 1 drifted"},
		{"check", []string{".tsune/checks.yaml", "checks:\n  - name: newer\n    command: 'false'\n"}, "1 of 1 repository checks failed: newer"},
		{"verify", []string{".tsune/verify/state/SKILL.md", strings.ReplaceAll(stateFormal, "grep -qx safe state.txt", `"false"`)}, "1 failed"},
		{"push", nil, "▸ Push the branch"},
		{"check", []string{".tsune/checks.yaml", stateChecks}, "All 1 repository checks passed"},
	} {
		if step.later != nil {
			changeBase(t, origin, "main", step.later...)
		}
		served.Contacts()
		code, stdout, stderr := tsune(t, step.name)
		if !strings.Contains(stdout+stderr, step.want) {
			t.Errorf("%s: code = %d, stdout = %s, stderr = %s, want %q", step.name, code, stdout, stderr, step.want)
		}
		if contacts := served.Contacts(); len(contacts) == 0 || contacts[0] != "git-upload-pack" || step.name != "push" && len(contacts) != 1 {
			t.Errorf("%s asked the forge for %q, want the base once", step.name, contacts)
		}
	}
	if head := runGitCLI(t, ".", "rev-parse", "HEAD"); pushedBranch(t, origin) != head || controlFile(t, control, contract.ChecksFile) == "" {
		t.Errorf("the forge has %q, want %s", pushedBranch(t, origin), head)
	}
}

func TestWithoutTheBaseFromTheForgeNoCommandGoesOn(t *testing.T) {
	const older = `{"head":"older","checks":[]}`
	for answer, fail := range forgesWithoutTheBase {
		t.Run(answer, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			fail(t, remote)
			for name, arguments := range workCommands {
				writeControlFiles(t, control, map[string]string{
					contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`, contract.ChecksFile: older, contract.VerifyFile: older,
				})
				code, stdout, stderr := tsune(t, arguments...)
				if code == 0 || code == noWorkCode || !strings.Contains(stderr, "the forge did not give the base branch origin/main: ") || strings.Contains(stderr, "refs/remotes") {
					t.Errorf("%s: code = %d, stdout = %s, stderr = %s, want that the forge did not give the base", name, code, stdout, stderr)
				}
				if checksRan(t, control) != 0 || strings.Contains(stdout, "approve") || strings.Contains(stdout, "grep") {
					t.Errorf("%s did its work without a base: %s", name, stdout)
				}
				if file := map[string]string{"check": contract.ChecksFile, "verify": contract.VerifyFile}[name]; file != "" && controlFile(t, control, file) != "" {
					t.Errorf("%s left %s: %s", name, file, controlFile(t, control, file))
				}
			}
			if code, stdout, stderr := tsune(t, "base"); code == 0 || code == noWorkCode || stdout != "" || !strings.Contains(stderr, "the forge did not give the base branch origin/main: ") {
				t.Errorf("base: code = %d, stdout = %q, stderr = %s, want that the forge did not give the base", code, stdout, stderr)
			}
		})
	}
}

func TestAnEvalJobAsksNoForgeForItsBase(t *testing.T) {
	control, origin, served := servedStep(t, "main", cloneStep)
	base := runGitCLI(t, ".", "rev-parse", "HEAD")
	commitWork(t, ".", "unsafe")
	changeBase(t, origin, "main", ".tsune/checks.yaml", "checks:\n  - name: newer\n    command: 'true'\n")
	runGitCLI(t, ".", "update-ref", "refs/remotes/origin/main", "HEAD")
	t.Setenv(contract.BaseSHAEnv, base)
	t.Setenv(contract.BaseRefEnv, "HEAD")
	requireChecked(t, control, "unsafe")
	requireBase(t, base)
	if contacts := served.Contacts(); len(contacts) != 0 {
		t.Errorf("the forge was asked for %q", contacts)
	}
}

func TestAVerdictIsReadWithoutTheForge(t *testing.T) {
	control, _, served := servedStep(t, "main", cloneStep)
	writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
	if code, stdout, stderr := tsune(t, "gate"); code != 0 || !strings.Contains(stdout, "approve (low)") || len(served.Contacts()) != 0 {
		t.Errorf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
}

func TestABranchWithNoWorkIsNeitherCheckedNorPushed(t *testing.T) {
	newer := func(t *testing.T, origin string) { changeBase(t, origin, "main", "person.txt", "person\n") }
	for _, test := range []struct {
		name, base, setup string
		contacts          int
		change            func(t *testing.T, origin string)
	}{
		{"no commit in a shallow clone", "main", shallowStep, 1, func(*testing.T, string) {}},
		{"a base that moved on", "main", cloneStep, 1, newer},
		{"a ref at another commit", "main", cloneStep, 1, func(t *testing.T, _ string) { moveRef(t, "update-ref refs/remotes/origin/main EMPTY") }},
		{"a file that is not committed, with the default branch", "", cloneStep, 1, func(t *testing.T, _ string) {
			if err := os.WriteFile("state.txt", []byte("unsafe\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"work that the base has, with a base that moved on", "main", cloneStep, 1, func(t *testing.T, origin string) {
			commitWork(t, ".", "unsafe")
			runGitCLI(t, ".", "push", "--quiet", origin, "HEAD:refs/heads/main")
			newer(t, origin)
		}},
		{"an eval job", "main", cloneStep, 0, func(t *testing.T, _ string) {
			t.Setenv(contract.BaseSHAEnv, runGitCLI(t, ".", "rev-parse", "HEAD"))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, origin, served := servedStep(t, test.base, test.setup)
			test.change(t, origin)
			t.Setenv(contract.StartedByEnv, "alice")
			t.Setenv(contract.StartedByEmailEnv, "alice@example.test")
			seen := filepath.Join(t.TempDir(), "seen")
			setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "touch '" + seen + "'" })
			refs := func() string { return runGitCLI(t, origin, "for-each-ref") + runGitCLI(t, ".", "rev-parse", "HEAD") }
			before, want := refs(), "no work beyond "
			if os.Getenv(contract.BaseSHAEnv) == "" {
				want += contract.ShownRef(contract.BaseRef(test.base))
			}
			served.Contacts()

			writeControlFiles(t, control, map[string]string{contract.ChecksFile: `{"head":"older","checks":[]}`})
			code, stdout, stderr := tsune(t, "check")
			if code != 0 || !strings.Contains(stdout, want) || checksRan(t, control) != 0 || controlFile(t, control, contract.ChecksFile) != "" {
				t.Errorf("check: code = %d, stdout = %s, stderr = %s, checks.json = %s, want %q", code, stdout, stderr, controlFile(t, control, contract.ChecksFile), want)
			}
			if contacts := served.Contacts(); len(contacts) != test.contacts {
				t.Errorf("check asked the forge for %q", contacts)
			}

			if code, stdout, stderr := tsune(t, "base"); code != noWorkCode || stdout != "" || !strings.Contains(stderr, want) {
				t.Errorf("base: code = %d, stdout = %q, stderr = %s, want %d and no commit", code, stdout, stderr, noWorkCode)
			}
			served.Contacts()

			code, stdout, stderr = push(t)
			if code != noWorkCode || !strings.Contains(stderr, want) || strings.Contains(stderr, "refs/remotes") {
				t.Errorf("push: code = %d, stdout = %s, stderr = %s, want %d and %q", code, stdout, stderr, noWorkCode, want)
			}
			if after := refs(); after != before {
				t.Errorf("push changed\n%s\nto\n%s", before, after)
			}
			if contacts := served.Contacts(); len(contacts) != test.contacts || slices.Contains(contacts, "git-receive-pack") {
				t.Errorf("push asked the forge for %q", contacts)
			}
			for _, name := range []string{contract.PatchFile, contract.PushHeldFile} {
				if body := controlFile(t, control, name); body != "" {
					t.Errorf("push left %s: %s", name, body)
				}
			}
			if _, err := os.Stat(seen); err == nil {
				t.Error("the scanner ran")
			}
		})
	}
}

func TestAnyCommitBeyondTheBaseIsWork(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, origin string){
		"an empty commit": func(t *testing.T, _ string) {
			runGitCLI(t, ".", "commit", "--quiet", "--allow-empty", "-m", "Run the checks again")
		},
		"a change that a later commit undoes": func(t *testing.T, _ string) {
			commitFile(t, ".", "notes.txt", "notes\n")
			runGitCLI(t, ".", "revert", "--no-edit", "HEAD")
		},
		"work that the branch of the job has on the forge": func(t *testing.T, origin string) {
			commitWork(t, ".", "safe")
			runGitCLI(t, ".", "push", "--quiet", origin, "HEAD")
			runGitCLI(t, ".", "update-ref", "refs/remotes/origin/tsune/j_1", "HEAD")
		},
		"a merge of the base": func(t *testing.T, origin string) {
			commitWork(t, ".", "safe")
			changeBase(t, origin, "main", "person.txt", "person\n")
			runGitCLI(t, ".", "fetch", "--quiet", origin, "refs/heads/main")
			runGitCLI(t, ".", "merge", "--quiet", "--no-edit", "FETCH_HEAD")
		},
		"only a merge that changes no file": func(t *testing.T, origin string) {
			changeBase(t, origin, "main", "person.txt", "person\n")
			runGitCLI(t, ".", "fetch", "--quiet", origin, "refs/heads/main")
			runGitCLI(t, ".", "merge", "--quiet", "--no-ff", "--no-edit", "FETCH_HEAD")
			if commits := runGitCLI(t, ".", "rev-list", "--parents", "FETCH_HEAD..HEAD"); len(strings.Fields(commits)) != 3 {
				t.Fatalf("beyond the base are %q, want one merge", commits)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			control, origin, _ := servedStep(t, "main", cloneStep)
			change(t, origin)
			code, stdout, stderr := tsune(t, "check")
			requireOutcome(t, control, "check", "safe", code, stdout, stderr)
			code, stdout, stderr = push(t)
			if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, origin) != head {
				t.Errorf("push: code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, origin), head)
			}
		})
	}
}

func TestAStepFailsWhenACheckMovesTheHead(t *testing.T) {
	const commit = "git commit -q --allow-empty -m During"
	for _, test := range []struct {
		name   string
		checks []string
		moved  bool
	}{
		{"a commit in a check that fails", []string{commit + "; exit 1"}, true},
		{"an earlier commit", []string{"git reset -q --hard HEAD~1"}, true},
		{"no commit", []string{"git symbolic-ref HEAD refs/heads/none"}, true},
		{"a commit in the last check", []string{"true", commit}, true},
		{"a commit that a later check undoes", []string{commit, "git reset -q --hard HEAD~1"}, true},
		{"the same commit after each check", []string{
			commit + "; git reset -q --hard HEAD~1", "git switch -q --detach HEAD~1; git switch -q tsune/j_1", `git worktree add -q --detach "$TSUNE_DIR/tree" HEAD~1`,
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			var declared strings.Builder
			declared.WriteString("checks:\n")
			for index, check := range test.checks {
				declared.WriteString("  - name: own" + strings.Repeat("-more", index) + "\n    command: " + check + "\n")
			}
			changeBase(t, remote, "main", ".tsune/checks.yaml", declared.String())
			writeControlFiles(t, control, map[string]string{contract.ChecksFile: `{"head":"older","checks":[]}`})
			head := runGitCLI(t, ".", "rev-parse", "HEAD")
			code, stdout, stderr := tsune(t, "check")
			written := controlFile(t, control, contract.ChecksFile)
			if test.moved && (code == 0 || !strings.Contains(stderr, "HEAD") || written != "") {
				t.Errorf("code = %d, stdout = %s, stderr = %s, checks.json = %s, want a failed step and no file", code, stdout, stderr, written)
			}
			if !test.moved && (code != 0 || !strings.Contains(written, head)) {
				t.Errorf("code = %d, stdout = %s, stderr = %s, checks.json = %s, want the checks passed at %s", code, stdout, stderr, written, head)
			}
		})
	}
}

func TestACommandNamesItsBaseInShort(t *testing.T) {
	for _, base := range []struct{ branch, want string }{{"main", "origin/main"}, {"", "origin/HEAD"}} {
		t.Run(base.want, func(t *testing.T) {
			_, remote := checkedStep(t, "safe")
			t.Setenv(contract.BaseBranchEnv, base.branch)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(base.branch))
			_, verified, _ := tsune(t, "verify")
			changeBase(t, remote, "main", ".tsune/checks.yaml", "checks: [\n")
			_, _, broken := tsune(t, "check")
			directory := filepath.Join(t.TempDir(), "person")
			runGitCLI(t, ".", "clone", "--quiet", remote, directory)
			runGitCLI(t, directory, "rm", "--quiet", ".tsune/checks.yaml")
			runGitCLI(t, directory, "commit", "--quiet", "-m", "Remove the checks")
			runGitCLI(t, directory, "push", "--quiet", "origin", "main")
			_, without, _ := tsune(t, "check")
			for said, want := range map[string]string{
				verified: "Formal checks from " + base.want + " (",
				broken:   ".tsune/checks.yaml on " + base.want,
				without:  base.want + " has no .tsune/checks.yaml, so there is nothing to check",
			} {
				if !strings.Contains(said, want) || strings.Contains(said, "refs/") {
					t.Errorf("the command says %s, want %q", said, want)
				}
			}
		})
	}
}
