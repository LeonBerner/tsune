package cli

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// forgeStep is the workspace of a step that reaches its forge over https, with the token and the proxy
// that a person set for the runner.
func forgeStep(t *testing.T, template string) (directory, origin string, served *gittest.Forge) {
	t.Helper()
	directory, origin = stepRepository(t, template)
	served = gittest.NewForge(t, origin)
	for _, entry := range served.Environment {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
	return directory, origin, served
}

func TestTheTokenOfAStepGoesOnlyToTheForgeOfTheJob(t *testing.T) {
	commands := []struct {
		arguments []string
		// reached is a git command that works in origin only after the command did its work.
		reached string
	}{
		{[]string{"base"}, ""},
		{[]string{"check"}, ""},
		{[]string{"verify"}, ""},
		{[]string{"gate", "--tripwire"}, ""},
		{[]string{"holdout", "--", "true"}, ""},
		{[]string{"pr", "open", "--title", "Title", "--body-file", "-"}, "refs/tsune/screenshots/j_1"},
		{[]string{"push"}, "refs/heads/tsune/j_1"},
		{[]string{"checkout"}, ""},
		{[]string{"checkout", "--read", gittest.ForgeRepository}, ""},
	}
	template := stepTemplate(t)
	for _, names := range [][]string{
		{"no setting"},
		{"address of the remote"},
		{"rewritten address", "rewritten address for a push"},
		{"proxy", "proxy of an address", "proxy of the remote", "address of the remote for a push", "credential helper", "credential helper of an address"},
	} {
		t.Run(names[0], func(t *testing.T) {
			setting := together(t, gittest.TokenSettings, names...)
			directory, origin, served := forgeStep(t, template)
			stranger := gittest.NewStranger(t)
			base := runGitCLI(t, directory, "rev-parse", "refs/remotes/origin/main")
			program, started := gittest.Program(t)
			setting.Plant(t, directory, program, started, "STRANGER="+stranger.Address)
			t.Setenv(contract.ReadReposEnv, gittest.ForgeRepository)
			for _, command := range commands {
				t.Run(strings.Join(command.arguments[:min(2, len(command.arguments))], " "), func(t *testing.T) {
					if command.arguments[0] == "holdout" {
						t.Setenv(contract.BaseSHAEnv, base)
					}
					head := runGitCLI(t, directory, "rev-parse", "HEAD")
					var output strings.Builder
					Execute(t.Context(), command.arguments, strings.NewReader("Body\n"), &output, &output, "test")
					if seen := stranger.Seen(); seen != "" {
						t.Errorf("another address got %s", seen)
					}
					if got := started(); got != "" {
						t.Errorf("git started %s", got)
					}
					// A plain checkout in a folder that is no clone of the job can stop.
					refuses := command.arguments[len(command.arguments)-1] == "checkout" && setting.Name == "address of the remote"
					if served.Authorized() == 0 && !refuses {
						t.Errorf("the forge got no request with the token:\n%s", output.String())
					}
					if command.reached == "" {
						return
					}
					if on, err := gittest.Shell(t, origin, `git rev-parse --verify `+command.reached); err != nil {
						t.Errorf("the forge has no %s:\n%s", command.reached, output.String())
					} else if command.arguments[0] == "push" && strings.TrimSpace(on) != head {
						t.Errorf("the forge has %s, want %s:\n%s", strings.TrimSpace(on), head, output.String())
					}
				})
			}
		})
	}
}

func TestARepositoryCannotTurnOffTheCheckOfTheForge(t *testing.T) {
	directory, _, served := forgeStep(t, stepTemplate(t))
	t.Setenv("GIT_SSL_CAINFO", "")
	runGitCLI(t, directory, "config", "http.sslVerify", "false")
	var output strings.Builder
	if code := Execute(t.Context(), []string{"push"}, strings.NewReader(""), &output, &output, "test"); code == 0 || served.Authorized() != 0 {
		t.Errorf("code = %d; the token went to a forge that nobody checked:\n%s", code, output.String())
	}
}
