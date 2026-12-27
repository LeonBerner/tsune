package runner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func forgeStepGit(t *testing.T) (git StepGit, served *gittest.Forge, directory, origin string) {
	t.Helper()
	directory, origin = gittest.Repository(t)
	served = gittest.NewForge(t, origin)
	workspace := gitWorkspace(t, directory)
	workspace.Environment = append(workspace.Environment, served.Environment...)
	workspace.Repository = gittest.ForgeRepository
	opened := openGit(t, workspace)
	return StepGit{workspaceGit: opened, config: filepath.Join(opened.folder, "config")}, served, directory, origin
}

func TestTheCommitOfABranchComesFromTheForgeAndChangesNoRef(t *testing.T) {
	t.Parallel()
	git, _, directory, origin := forgeStepGit(t)
	outside := filepath.Join(t.TempDir(), "outside")
	shell(t, directory, `git update-ref refs/remotes/origin/main HEAD; rm -f .git/FETCH_HEAD; ln -s "$OUTSIDE" .git/FETCH_HEAD`, "OUTSIDE="+outside)
	const refs = `git for-each-ref; git symbolic-ref HEAD; git config --local --list`
	before, want := shell(t, directory, refs), shell(t, origin, `git rev-parse refs/heads/main`)
	for _, branch := range []string{"main", ""} {
		if got, err := git.FetchBranch(t.Context(), branch); err != nil || got != want {
			t.Errorf("branch %q = %q, err = %v, want %s", branch, got, err, want)
		}
	}
	if after := shell(t, directory, refs); after != before {
		t.Errorf("the repository has\n%s\nwant\n%s", after, before)
	}
	if _, err := os.Lstat(outside); err == nil {
		t.Error("git wrote through the link of the step")
	}
}

func TestAForgeThatDoesNotAnswerHoldsNoCommand(t *testing.T) {
	t.Parallel()
	git, served, _, _ := forgeStepGit(t)
	served.Slow(6 * time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if commit, err := git.FetchBranch(ctx, "main"); err == nil {
		t.Errorf("commit = %s", commit)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command ended after %s", took)
	}
}

func TestGitUsesNoBitmapForAPush(t *testing.T) {
	t.Parallel()
	directory, _ := gittest.Repository(t)
	shell(t, directory, `git repack -adbq; chmod u+w .git/objects/pack/*.bitmap; for list in .git/objects/pack/*.bitmap; do echo other > "$list"; done`)
	const list = `git pack-objects --revs --all --stdout -q 2>&1 > .git/pack < /dev/null`
	if said := shell(t, directory, list); !strings.Contains(said, "bitmap") {
		t.Fatalf("plain git does not read the list: %q", said)
	}
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	if said, err := git.Run(t.Context(), io.Discard, "pack-objects", "--revs", "--all", "--stdout", "-q"); err != nil || said != "" {
		t.Errorf("err = %v, git says %q", err, said)
	}
}
