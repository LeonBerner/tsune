package ship

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
)

func TestAPersonMergesWhereARebaseWouldReplayAMergeCommit(t *testing.T) {
	repo := mergeRepo(t, `text docs/guide.md Shared`, `
base; git tag start; echo more > more.txt; commit More; git switch -q -C tsune/j_1 main; text docs/guide.md Job; git add -A
git reset -q --hard $(git commit-tree $(git write-tree) -p main -p start -m Merge)`)
	if count := run(t, repo, "rev-list", "--count", "--merges", "main..tsune/j_1"); count != "1" {
		t.Fatalf("the branch has %s merge commits, want 1", count)
	}
	pull, got := settle(t, repo, asRebase)
	if pull.merged || pull.updates != 0 || got.Outcome != LeftOpen || !strings.Contains(got.Message, "the branch has a merge commit") {
		t.Errorf("merged = %t after %d updates, look = %+v; want it left open, because of the merge commit", pull.merged, pull.updates, got)
	}
}

func TestAPersonHearsThatTheForgeLeftOutAPartOfTheComparison(t *testing.T) {
	pull := &fakeGitHub{
		views:      []forge.PullRequest{open("sha1", forge.MergeReady)},
		checks:     [][]forge.Check{passed},
		comparison: forge.Comparison{Ahead: 1, Behind: 1, Incomplete: true, RebaseOnly: true},
	}
	if got := look(t, pull, Watch{Since: start, Head: "sha1"}, start); got.Outcome != LeftOpen || pull.updates+len(pull.merged) != 0 || !strings.Contains(got.Message, "did not list each change") {
		t.Errorf("look = %+v after %d updates and %d merges; want it left open with the reason", got, pull.updates, len(pull.merged))
	}
}

func TestARebaseThatTheForgeRefusesNeverUpdatesTheBranch(t *testing.T) {
	pull := &fakeGitHub{
		views:      []forge.PullRequest{open("sha1", forge.MergeReady), open("sha1", forge.MergeBehind)},
		checks:     [][]forge.Check{passed},
		refuse:     []string{"the base branch moved"},
		comparison: forge.Comparison{Ahead: 1, Behind: 1, RebaseOnly: true},
	}
	if got := look(t, pull, Watch{Since: start, Head: "sha1"}, start); got.Outcome != LeftOpen || pull.updates != 0 || len(pull.merged) != 1 {
		t.Errorf("look = %+v after %d updates and %d merges; want it left open after 1 refused merge", got, pull.updates, len(pull.merged))
	}
}
