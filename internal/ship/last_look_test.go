package ship_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/forge/github"
	"github.com/LeonBerner/tsune/internal/ship"
)

const harmlessDiff = "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1 +1 @@\n-old\n+new\n"

func TestTheLastLookReadsTheDiffSinceTheBaseBranchOfNow(t *testing.T) {
	fake := fakegh.Install(t, "tsune")
	remote, work := filepath.Join(t.TempDir(), "origin.git"), t.TempDir()
	git := func(args ...string) string { return forgetest.Git(t, work, args...) }
	git("init", "--quiet", "--bare", "--initial-branch=main", remote)
	git("init", "--quiet", "--initial-branch=main")
	commit := func(file, text string) string {
		if err := os.WriteFile(filepath.Join(work, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "--all")
		git("commit", "--quiet", "-m", file)
		return git("rev-parse", "HEAD")
	}
	commit("AGENTS.md", "Run the tests.\n")
	git("push", "--quiet", remote, "main")
	edit := commit("AGENTS.md", "Run each test.\n")
	commit("AGENTS.md", "Run the tests.\n")
	head := commit("notes.md", "new\n")
	git("push", "--quiet", remote, "main:refs/heads/tsune/j_1", edit+":refs/heads/main")
	fake.SetRemote(remote)
	fake.SetBranchPR("tsune/j_1", 7, "OPEN", false)
	fake.SetDiff(7, harmlessDiff)

	pull := forge.PullOn(github.New(nil), forge.RepoRef{Host: forge.GitHubHost, Owner: "owner", Name: "repo"}, 7)
	now := time.Now()
	got, err := ship.LookOnce(t.Context(), pull, ship.Watch{Since: now, Head: head}, now)
	if err != nil || got.Outcome != ship.LeftOpen || !strings.Contains(got.Message, "modifies agent instructions AGENTS.md") || len(fake.Merged()) != 0 {
		t.Errorf("look = %+v, %v, merged %v; want the pull request open for a person", got, err, fake.Merged())
	}
}
