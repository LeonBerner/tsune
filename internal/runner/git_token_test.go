package runner

import (
	"os"
	"slices"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func TestTheRunnerSendsTheTokenOnlyToTheForgeOfTheJob(t *testing.T) {
	_, later := gittest.Repository(t)
	checkpoint := checkpointOnALaterBase(t, later)
	for _, setting := range gittest.TokenSettings {
		t.Run(setting.Name, func(t *testing.T) {
			t.Parallel()
			directory, origin := gittest.Repository(t)
			useOrigin(t, origin, later)
			served, stranger := gittest.NewForge(t, origin), gittest.NewStranger(t)
			if output, err := gittest.Shell(t, directory, `git reset -q --hard; git clean -qfd; git remote set-url origin `+gittest.ForgeURL); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			program, started := gittest.Program(t)
			setting.Plant(t, directory, program, started, "STRANGER="+stranger.Address)
			workspace := Workspace{Directory: directory, Control: t.TempDir(), Environment: slices.Concat([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1"}, served.Environment)}
			if err := restoreCheckpoint(t.Context(), workspace, checkpoint, gittest.ForgeRepository, nil); err != nil {
				t.Errorf("the next run did not get the work: %v", err)
			}
			if seen := stranger.Seen(); seen != "" {
				t.Errorf("another address got %s", seen)
			}
			if got := started(); got != "" {
				t.Errorf("git started %s", got)
			}
			if served.Authorized() == 0 {
				t.Error("the forge got no request with the token")
			}
		})
	}
}
