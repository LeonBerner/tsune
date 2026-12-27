package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const stepOrigin = gittest.ForgeURL

// stepRepository is the workspace of a step whose forge does not answer.
func stepRepository(t *testing.T, template string) (directory, origin string) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(template)); err != nil {
		t.Fatal(err)
	}
	directory, origin = filepath.Join(root, "work"), filepath.Join(root, "origin.git")
	control := t.TempDir()
	image := "\x89PNG\r\n\x1a\n" + strings.Repeat("0", 64)
	for name, body := range map[string]string{
		contract.GateFile:                      `{"decision":"approve","risk":"low","reason":"Small"}`,
		contract.RouteFile:                     `{"playbook":"frontend","reason":"r","screens":[{"name":"Toast","light":"light.png","dark":"dark.png"}]}`,
		contract.ScreenshotsDir + "/light.png": image,
		contract.ScreenshotsDir + "/dark.png":  image,
	} {
		file := filepath.Join(control, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{
		"HOME": t.TempDir(), "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "url." + origin + ".insteadOf", "GIT_CONFIG_VALUE_0": stepOrigin,
		"TSUNE_DIR": control, "TSUNE_JOB_ID": "j_1", "TSUNE_REPO": gittest.ForgeRepository, "TSUNE_BASE_BRANCH": "main",
		"TSUNE_FORGE_KIND": "forgejo", "TSUNE_FORGE_TOKEN": gittest.ForgeToken, "TSUNE_FORGE_API_URL": "http://127.0.0.1:1", "TSUNE_REPLAY_PR": "3",
		contract.BaseRefEnv: contract.BaseRef("main"), contract.BranchEnv: "tsune/j_1", contract.PushGuardEnv: "", contract.PushAllowedByEnv: "", contract.BaseSHAEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(directory)
	return directory, origin
}

// stepTemplate has work that each command reads.
func stepTemplate(t *testing.T) string {
	t.Helper()
	directory, _ := gittest.Repository(t)
	if output, err := gittest.Shell(t, directory, `
git stash -q -u
git switch -q main
echo before > held_test.go; git add .; git commit -qm 'Add a test'
git push -q origin main main:tsune/j_1
echo after > held_test.go; git commit -qam 'Change a test'
git push -q origin HEAD:refs/pull/3/head
git reset -q --hard origin/main
git switch -q tsune/j_1
git rebase -q main
echo work > work_test.go; git add .; git commit -qm Work
git stash pop -q
git remote set-url origin `+stepOrigin); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return filepath.Dir(directory)
}

func TestACommandInAStepStartsNoProgramThatAnEarlierStepNamed(t *testing.T) {
	commands := [][]string{
		{"check"},
		{"verify"},
		{"gate", "--tripwire"},
		{"holdout", "--", "true"},
		{"pr", "open", "--title", "Title", "--body-file", "-"},
		{"push"},
		{"checkout"},
		{"blame", "README.md"},
		{"job", "start", "--url", "http://127.0.0.1:1", "--token", "reader", "Work"},
	}
	template := stepTemplate(t)
	for _, setting := range gittest.Settings {
		t.Run(setting.Name, func(t *testing.T) {
			directory, _ := stepRepository(t, template)
			base := runGitCLI(t, directory, "rev-parse", "origin/main")
			program, started := gittest.Program(t)
			setting.Plant(t, directory, program, started, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0="+os.Getenv("GIT_CONFIG_KEY_0"), "GIT_CONFIG_VALUE_0="+stepOrigin)
			for _, command := range commands {
				t.Run(command[0], func(t *testing.T) {
					if command[0] == "holdout" {
						t.Setenv(contract.BaseSHAEnv, base)
					}
					var output strings.Builder
					Execute(t.Context(), command, strings.NewReader("Body\n"), &output, &output, "test")
					if got := started(); got != "" {
						t.Errorf("git started %s", got)
					}
					said := output.String()
					readOrigin := strings.Contains(said, "127.0.0.1:1") || strings.Contains(said, "origin does not name a repository")
					if strings.Contains(said, "unknown flag") || command[0] == "job" && !readOrigin {
						t.Errorf("the command stopped before its work:\n%s", said)
					}
				})
			}
		})
	}
}
