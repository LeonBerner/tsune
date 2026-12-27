package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	writesTitle    = `echo Title > "$TSUNE_DIR/pr-title.txt"; echo Body > "$TSUNE_DIR/pr-body.md"`
	approvesChange = `echo '{"decision":"approve","risk":"low","reason":"Small"}' > "$TSUNE_DIR/merge-gate.json"`
	noChange       = "The work needed no change.\n"
)

type scriptRun struct {
	code   int
	output string
	agents string
	opened int
}

func shippedScripts(t *testing.T) func(t *testing.T, script string, agents map[string]string) scriptRun {
	t.Helper()
	folder, err := filepath.Abs("../../examples/factory/scripts")
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return func(t *testing.T, script string, agents map[string]string) scriptRun {
		t.Helper()
		programs := t.TempDir()
		started, opened := filepath.Join(programs, "started"), filepath.Join(programs, "opened")
		files := map[string]string{
			"tsune": `#!/bin/sh
case "$1 $2" in
"agent "*) echo "$2" >> '` + started + `'; exec sh -e '` + programs + `'/"agent-$2" ;;
"pr open") echo opened >> '` + opened + `'; echo https://forge.example.test/pr/1; exit ;;
esac
` + asTsuneEnv + `=1 exec '` + executable + `' "$@"
`,
		}
		for name, body := range agents {
			files["agent-"+name] = body
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(programs, name), []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		command := exec.Command("/bin/sh", filepath.Join(folder, script))
		command.Env = append(os.Environ(), "PATH="+programs+string(os.PathListSeparator)+os.Getenv("PATH"), "GIT_AUTHOR_NAME=tester", "GIT_AUTHOR_EMAIL=tester@example.test")
		output, err := command.CombinedOutput()
		if err != nil && command.ProcessState == nil {
			t.Fatal(err)
		}
		return scriptRun{
			code: command.ProcessState.ExitCode(), output: string(output),
			agents: strings.Join(strings.Fields(controlFile(t, programs, "started")), " "), opened: strings.Count(controlFile(t, programs, "opened"), "opened"),
		}
	}
}

func TestNoRefOfTheWorkspaceDecidesWhatAScriptDoes(t *testing.T) {
	run := shippedScripts(t)
	for name, script := range map[string]string{
		"nothing":                     "rev-parse HEAD",
		"the base":                    "update-ref refs/remotes/origin/main HEAD",
		"the base, at another commit": "update-ref refs/remotes/origin/main EMPTY",
		"the base is not there":       "update-ref -d refs/remotes/origin/main",
		"a tag":                       "tag origin/main HEAD",
	} {
		move := func(t *testing.T) {
			t.Helper()
			runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(script, "EMPTY", emptyCommit(t)))...)
		}
		t.Run(name+"/unsafe", func(t *testing.T) {
			control, remote := checkedStep(t, "unsafe")
			move(t)
			check := run(t, "check.sh", map[string]string{"fix-checks": ":"})
			if check.code == 0 || check.agents != "fix-checks" || checksRan(t, control) != 2 || !strings.Contains(check.output, "1 of 1 repository checks failed: state") {
				t.Errorf("check.sh: %+v, the check ran %d times", check, checksRan(t, control))
			}
			gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": approvesChange})
			if gate.code != 0 || gate.agents != "merge-gate" || !strings.Contains(controlFile(t, control, contract.GateFile), `"human_review"`) {
				t.Errorf("merge-gate.sh: %+v, merge-gate.json = %s", gate, controlFile(t, control, contract.GateFile))
			}
			if head := pushedBranch(t, remote); head != "" {
				t.Errorf("the forge has %s", head)
			}
		})
		t.Run(name+"/safe", func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			move(t)
			if check := run(t, "check.sh", nil); check.code != 0 || check.agents != "" || checksRan(t, control) != 1 {
				t.Errorf("check.sh: %+v, the check ran %d times", check, checksRan(t, control))
			}
			publish := run(t, "publish.sh", map[string]string{"publish": writesTitle})
			result := controlFile(t, control, "result.md")
			if publish.code != 0 || publish.agents != "publish" || publish.opened != 1 || result != "Opened: https://forge.example.test/pr/1\n" {
				t.Errorf("publish.sh: %+v, result.md = %s", publish, result)
			}
			if head := runGitCLI(t, ".", "rev-parse", "HEAD"); pushedBranch(t, remote) != head {
				t.Errorf("the forge has %q, want %s", pushedBranch(t, remote), head)
			}
		})
	}
}

func TestTheSecondRunOfTheChecksHasTheBaseOfTheForge(t *testing.T) {
	run := shippedScripts(t)
	for name, test := range map[string]struct {
		agent string
		fixed bool
	}{
		"a fix":            {"echo safe > state.txt; git commit -qam Fix", true},
		"a ref":            {"git update-ref refs/remotes/origin/main HEAD", false},
		"a ref and commit": {"git commit -q --allow-empty -m Fix; git update-ref refs/remotes/origin/main HEAD", false},
		"no commit":        {"echo safe > state.txt", false},
	} {
		t.Run(name, func(t *testing.T) {
			control, _ := checkedStep(t, "unsafe")
			check := run(t, "check.sh", map[string]string{"fix-checks": test.agent})
			if (check.code == 0) != test.fixed || check.agents != "fix-checks" {
				t.Errorf("check.sh: %+v, the check ran %d times", check, checksRan(t, control))
			}
		})
	}
}

func TestABranchWithNoWorkIsDoneWithoutAPullRequest(t *testing.T) {
	run := shippedScripts(t)
	for name, test := range map[string]struct {
		script, result, want string
	}{
		"nothing":               {"rev-parse HEAD", "", noChange},
		"a result of the job":   {"rev-parse HEAD", "It is there already.\n", "It is there already.\n"},
		"another commit":        {"update-ref refs/remotes/origin/main EMPTY", "", noChange},
		"the base is not there": {"update-ref -d refs/remotes/origin/main", "", noChange},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "unsafe")
			runGitCLI(t, ".", "reset", "--quiet", "--hard", "refs/remotes/origin/main")
			runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(test.script, "EMPTY", emptyCommit(t)))...)
			if test.result != "" {
				writeControlFiles(t, control, map[string]string{"result.md": test.result})
			}
			check, publish := run(t, "check.sh", nil), run(t, "publish.sh", nil)
			if check.code != 0 || check.agents != "" || checksRan(t, control) != 0 {
				t.Errorf("check.sh: %+v, the check ran %d times", check, checksRan(t, control))
			}
			if result := controlFile(t, control, "result.md"); publish.code != 0 || publish.agents != "" || publish.opened != 0 || result != test.want {
				t.Errorf("publish.sh: %+v, result.md = %q, want %q", publish, result, test.want)
			}
			if head := pushedBranch(t, remote); head != "" {
				t.Errorf("the forge has %s", head)
			}
		})
	}
}

func TestAScriptStopsWithoutTheBaseFromTheForge(t *testing.T) {
	run := shippedScripts(t)
	for answer, fail := range forgesWithoutTheBase {
		t.Run(answer, func(t *testing.T) {
			control, remote := checkedStep(t, "unsafe")
			fail(t, remote)
			writeControlFiles(t, control, map[string]string{contract.ChecksFile: `{"head":"older","checks":[{"name":"state","result":"fail"}]}`})
			check, publish := run(t, "check.sh", nil), run(t, "publish.sh", nil)
			gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": approvesChange})
			if check.code == 0 || check.agents != "" || checksRan(t, control) != 0 {
				t.Errorf("check.sh: %+v, the check ran %d times", check, checksRan(t, control))
			}
			if result := controlFile(t, control, "result.md"); publish.code == 0 || publish.agents != "" || publish.opened != 0 || result != "" || controlFile(t, control, contract.PatchFile) == "" {
				t.Errorf("publish.sh: %+v, result.md = %q, change.patch = %q", publish, result, controlFile(t, control, contract.PatchFile))
			}
			if gate.code == 0 || strings.Contains(gate.output, "approve") {
				t.Errorf("merge-gate.sh: %+v", gate)
			}
			for script, output := range map[string]string{"check.sh": check.output, "publish.sh": publish.output, "merge-gate.sh": gate.output} {
				if !strings.Contains(output, "the forge did not give the base branch origin/main") {
					t.Errorf("%s says %s", script, output)
				}
			}
		})
	}
}

func TestNothingFollowsAPushThatFails(t *testing.T) {
	run := shippedScripts(t)
	for name, test := range map[string]struct {
		change func(t *testing.T, remote string)
		want   string
	}{
		"the guard holds it": {func(t *testing.T, _ string) { commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n") }, "Push held: "},
		"the forge rejects it": {func(t *testing.T, remote string) {
			if err := os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte("#!/bin/sh\necho no workflows >&2\nexit 1\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "rejected the push: "},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			test.change(t, remote)
			publish := run(t, "publish.sh", nil)
			result := controlFile(t, control, "result.md")
			if publish.code == 0 || publish.code == noWorkCode || publish.agents != "" || publish.opened != 0 || result != "" || !strings.Contains(publish.output, test.want) {
				t.Errorf("publish.sh: %+v, result.md = %q, want %q", publish, result, test.want)
			}
		})
	}
}

func TestNoAgentGetsChecksThatMovedTheHead(t *testing.T) {
	run := shippedScripts(t)
	for name, command := range map[string]string{
		"a check that passes": "git commit -q --allow-empty -m During",
		"a check that fails":  "git commit -q --allow-empty -m During; exit 1",
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			changeBase(t, remote, "main", ".tsune/checks.yaml", "checks:\n  - name: own\n    command: "+command+"\n")
			runGitCLI(t, ".", "fetch", "--quiet", remote, "refs/heads/main:refs/remotes/origin/main")
			check := run(t, "check.sh", map[string]string{"fix-checks": ":"})
			if check.code == 0 || check.agents != "" || !strings.Contains(check.output, "HEAD") || controlFile(t, control, contract.ChecksFile) != "" {
				t.Errorf("check.sh: %+v, checks.json = %s", check, controlFile(t, control, contract.ChecksFile))
			}
		})
	}
}
