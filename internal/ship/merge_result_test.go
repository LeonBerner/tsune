package ship

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

const mergeTools = `
commit() { git add -A; git commit -qm "$1"; }
base() { git switch -q main; }
job() { git switch -q tsune/j_1; }
text() { mkdir -p "$(dirname "$1")"; printf 'Read the change.\nRead each file.\nSay what is wrong.\nSay how to repair it.\n%s\n' "$2" > "$1"; }
move() { mkdir -p "$(dirname "$2")"; git mv "$1" "$2"; commit Move; }
`

func mergeRepo(t *testing.T, shared, script string) string {
	t.Helper()
	repo := guardRepo(t)
	if output, err := gittest.Shell(t, repo, mergeTools+"base\n"+shared+"\ncommit Shared; git branch -qf tsune/j_1 main; job\n"+script+"\ngit switch -q --detach"); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return repo
}

const (
	asMerge  = `git merge -q --no-ff --no-edit tsune/j_1`
	asRebase = `git rebase -q main tsune/j_1; git switch -q -C main`
)

// gitPull is a pull request whose forge merges with Git itself. Its Git follows
// a moved folder without a conflict, as the settings of a forge can make it do.
type gitPull struct {
	forge.Pull
	t          *testing.T
	repo, way  string
	mergeState forge.MergeState
	merged     bool
	updates    int
}

func (p *gitPull) shell(script string) error {
	output, err := gittest.Shell(p.t, p.repo, "git config merge.directoryRenames true\n"+script)
	if err != nil {
		if _, stop := gittest.Shell(p.t, p.repo, "git merge --abort || git rebase --abort; git switch -q --detach"); stop != nil {
			p.t.Fatalf("%v\n%s", err, output)
		}
		return forge.Classify(forge.Conflict, errors.New(output))
	}
	return nil
}

func (p *gitPull) Name() string { return "GitHub" }

func (p *gitPull) Read(context.Context) (forge.PullRequest, error) {
	return open(run(p.t, p.repo, "rev-parse", "tsune/j_1"), p.mergeState), nil
}

func (p *gitPull) Checks(context.Context) ([]forge.Check, error) { return passed, nil }

func (p *gitPull) RequiredChecks(context.Context) ([]forge.RequiredCheck, error) { return nil, nil }

func (p *gitPull) Diff(_ context.Context, base, head string) (string, error) {
	common, _, _ := strings.Cut(run(p.t, p.repo, "merge-base", base, head), "\n")
	return run(p.t, p.repo, "diff", common, head) + "\n", nil
}

func (p *gitPull) Compare(_ context.Context, head string) (forge.Comparison, error) {
	found := forgetest.Compare(p.t, p.repo, "main", head)
	found.RebaseOnly = p.way == asRebase
	return found, nil
}

func (p *gitPull) Parents(_ context.Context, sha string) ([]string, error) {
	return strings.Fields(run(p.t, p.repo, "log", "-1", "--format=%P", sha)), nil
}

func (p *gitPull) OnBase(_ context.Context, sha string) (bool, error) {
	return run(p.t, p.repo, "rev-list", "--count", "main.."+sha) == "0", nil
}

func (p *gitPull) UpdateBranch(context.Context) error {
	p.updates++
	return p.shell("git switch -q tsune/j_1; git merge -q --no-ff --no-edit main; git switch -q --detach")
}

func (p *gitPull) Merge(context.Context, string) (forge.MergeResult, error) {
	if err := p.shell("git switch -q main; " + p.way + "; git switch -q --detach"); err != nil {
		return forge.MergeResult{}, err
	}
	p.merged = true
	return forge.MergeResult{MergeSHA: run(p.t, p.repo, "rev-parse", "main")}, nil
}

func settle(t *testing.T, repo, way string) (*gitPull, Look) {
	t.Helper()
	return settlePull(t, &gitPull{t: t, repo: repo, way: way, mergeState: forge.MergeReady})
}

func settlePull(t *testing.T, pull *gitPull) (*gitPull, Look) {
	t.Helper()
	watch := Watch{Since: start, Head: run(t, pull.repo, "rev-parse", "tsune/j_1")}
	for minute := range 20 {
		got, err := LookOnce(t.Context(), pull, watch, start.Add(time.Duration(minute)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != Waiting {
			return pull, got
		}
		watch = got.Watch
	}
	t.Fatal("the looks never end")
	return nil, Look{}
}

func landed(t *testing.T, repo, way string) []string {
	t.Helper()
	output, err := gittest.Shell(t, repo, `
git clone -q . "$FORGE"; cd "$FORGE"; git config merge.directoryRenames true
git switch -q tsune/j_1; git switch -q main; git tag before
{ `+way+`; } > merge.log 2>&1 || { cat merge.log; exit 1; }
git diff --no-renames --name-only before HEAD`, "FORGE="+filepath.Join(t.TempDir(), "forge"))
	if err != nil {
		t.Fatalf("the branch does not land: %v\n%s", err, output)
	}
	return strings.Fields(output)
}

const (
	prompt     = `text prompts/reviewer.md Shared`
	editPrompt = `text prompts/reviewer.md Job; commit Edit; `
	movePrompt = `base; move prompts/reviewer.md .tsune/agents/reviewer.md; `
	reviewer   = ".tsune/agents/reviewer.md"
	dates      = `at() { export GIT_AUTHOR_DATE="2026-01-01T0$1:00:00Z" GIT_COMMITTER_DATE="2026-01-01T0$1:00:00Z"; }; at 1; `
)

func TestAPersonSeesEachMergeThatChangesAProtectedPath(t *testing.T) {
	for _, test := range []struct {
		name, shared, script, way, path string
		bases                           int
	}{
		{"a file that the base moved into a protected folder", prompt, editPrompt + movePrompt, asMerge, reviewer, 1},
		{"a file that the base moved and changed", prompt,
			`{ echo Job; cat prompts/reviewer.md; } > new; mv new prompts/reviewer.md; commit Edit; ` + movePrompt + `echo Base >> .tsune/agents/reviewer.md; commit Edit`, asMerge, reviewer, 1},
		{"a file that the base moved to a protected name", `text docs/guide.md Shared`,
			`text docs/guide.md Job; commit Edit; base; move docs/guide.md docs/AGENTS.md`, asMerge, "docs/AGENTS.md", 1},
		{"a new file in a folder that the base moved to the root", `text conf/a.yml A; text conf/b.yml B`,
			`text conf/.mcp.json New; commit New; base; git mv conf/a.yml conf/b.yml .; commit Move`, asMerge, ".mcp.json", 1},
		{"a new file in a folder that the base moved to docs", `text tools/a.md A; text tools/b.md B`,
			`text tools/CODEOWNERS New; commit New; base; move tools docs`, asMerge, "docs/CODEOWNERS", 1},
		{"a new file in a folder that the base moved to db", `text sqls/a.txt A; text sqls/b.txt B`,
			`text sqls/2.sql New; commit New; base; move sqls db`, asMerge, "db/2.sql", 1},
		{"an old text, and the older merge base has the text of the base branch", `text .tsune/agents/reviewer.md Old`, dates + `
base; at 2; text .tsune/agents/reviewer.md New; commit New; git tag start
git switch -q -c side HEAD~1; at 3; echo side > side.txt; commit Side
base; at 4; git merge -q --no-ff --no-edit side
git switch -q -C tsune/j_1 start; at 5; text .tsune/agents/reviewer.md Old; commit Back; git merge -q --no-ff --no-edit side`, asMerge, reviewer, 2},
		{"an old text, and the newer merge base has the text of the base branch", `text .tsune/agents/reviewer.md Old`, dates + `
git switch -q -c side main; at 2; echo side > side.txt; commit Side
base; at 3; text .tsune/agents/reviewer.md New; commit New; git tag start
at 4; git merge -q --no-ff --no-edit side
git switch -q -C tsune/j_1 start; at 5; text .tsune/agents/reviewer.md Old; commit Back; git merge -q --no-ff --no-edit side`, asMerge, reviewer, 2},
		{"a link in the place of a protected folder", `ln -s tools .claude`, dates + `
base; at 2; git rm -q .claude; commit Remove; git tag start
git switch -q -c side HEAD~1; at 3; echo side > side.txt; commit Side
base; at 4; git merge -q --no-ff --no-edit side
git switch -q -C tsune/j_1 start; at 5; ln -s tools .claude; commit Back; git merge -q --no-ff --no-edit side`, asMerge, ".claude", 2},
		{"a move that both sides took back, and another file at its path", `text .github/workflows/ci.yml Real; text tools/new.yml Other`, dates + `
git switch -q -c side main; at 2; mkdir -p tools/ci; git mv .github/workflows/ci.yml tools/ci/ci.yml; commit Move
base; at 3; echo more > more.txt; commit More; git tag start
at 4; git merge -q --no-ff --no-edit -s ours side
git switch -q -C tsune/j_1 start; at 5; git merge -q --no-ff --no-edit -s ours side; mkdir -p tools/ci; move tools/new.yml tools/ci/ci.yml`, asMerge, ".github/workflows/ci.yml", 2},
		{"a rebase of a commit that the base has and the job took back", `text .tsune/agents/reviewer.md Shared`, `
text .tsune/agents/reviewer.md Job; commit Edit; git tag edit; text .tsune/agents/reviewer.md Shared; commit Back
base; echo more > more.txt; commit More; git cherry-pick edit > /dev/null`, asRebase, reviewer, 1},
		{"a rebase of a file that the base moved", prompt, editPrompt + movePrompt, asRebase, reviewer, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := mergeRepo(t, test.shared, test.script)
			if bases := strings.Fields(run(t, repo, "merge-base", "--all", "main", "tsune/j_1")); len(bases) != test.bases {
				t.Fatalf("the merge bases are %v, want %d", bases, test.bases)
			}
			if paths := landed(t, repo, test.way); !slices.Contains(paths, test.path) {
				t.Fatalf("the merge changes %q, want %s", paths, test.path)
			}
			pull, got := settle(t, repo, test.way)
			if pull.merged || got.Outcome != LeftOpen {
				t.Errorf("merged = %t, look = %+v; want the pull request open for a person", pull.merged, got)
			}
			if test.way == asRebase && pull.updates != 0 {
				t.Errorf("Tsune updated the branch %d times, but an update can hide what a rebase does", pull.updates)
			}
		})
	}
}

func TestAMergeUpdatesTheBranchOnlyForAResultThatIsNotCertain(t *testing.T) {
	const (
		newer  = `base; text .github/workflows/ci.yml Base; text AGENTS.md Base; text docs/new.md Base; commit Newer; `
		edit   = `text docs/guide.md Job; commit Edit; `
		shared = `text docs/guide.md Shared; text docs/old.md Shared; text notes.md Shared`
	)
	for _, test := range []struct {
		name, script, way string
		updates           int
	}{
		{"the base changed protected files", edit + newer, asMerge, 0},
		{"both sides changed one file in two places", `{ echo Job; cat docs/guide.md; } > new; mv new docs/guide.md; commit Edit; base; echo Base >> docs/guide.md; commit Edit`, asMerge, 0},
		{"the branch has several commits", edit + `text docs/more.md Job; commit More; ` + newer, asMerge, 0},
		{"a rebase of one commit", edit + newer, asRebase, 0},
		{"a rebase of one commit on the tip of the base", edit + `git mv docs/old.md docs/older.md; git commit -q --amend --no-edit`, asRebase, 0},
		{"the branch has the whole base, and it moved a file", `git mv docs/old.md docs/older.md; commit Move`, asMerge, 0},
		{"the branch has the whole base, and it repaired a conflict", `text notes.md Job; commit Edit; base; text notes.md Base; move docs/old.md docs/older.md
job; git merge -q main > /dev/null || true; text notes.md Both; commit Merge`, asMerge, 0},
		{"the base moved another file", edit + `base; move docs/old.md docs/older.md`, asMerge, 1},
		{"the base removed another file", edit + `base; git rm -q docs/old.md; commit Remove`, asMerge, 1},
		{"the branch moved a file", `move docs/old.md docs/older.md; ` + newer, asMerge, 1},
		{"the branch merged an older base", edit + newer + `job; git merge -q --no-ff --no-edit main; base; echo more > more.txt; commit More`, asMerge, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			pull, got := settle(t, mergeRepo(t, shared, test.script), test.way)
			if !pull.merged || got.Outcome != Merged || pull.updates != test.updates {
				t.Errorf("merged = %t after %d updates, look = %+v; want a merge after %d", pull.merged, pull.updates, got, test.updates)
			}
		})
	}
}

func TestAPersonMergesWhereAForgeCanOnlyRebaseAndTheResultIsNotCertain(t *testing.T) {
	const (
		shared = `text docs/guide.md Shared; text docs/old.md Shared`
		edit   = `text docs/guide.md Job; commit Edit; `
	)
	for _, test := range []struct {
		name, script string
		state        forge.MergeState
		why          string
	}{
		{"two commits on the tip of the base", edit + `text docs/more.md Job; commit More`, forge.MergeReady, "the branch has 2 commits"},
		{"one commit, and the base moved another file", edit + `base; move docs/old.md docs/older.md`, forge.MergeReady, "a file moved or was removed since the branch started"},
		{"one commit, and the forge wants a branch that is up to date", edit + `base; echo more > more.txt; commit More`, forge.MergeBehind, "the branch is behind its base branch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pull, got := settlePull(t, &gitPull{t: t, repo: mergeRepo(t, shared, test.script), way: asRebase, mergeState: test.state})
			if pull.merged || pull.updates != 0 || got.Outcome != LeftOpen || !strings.Contains(got.Message, "allows only a rebase") || !strings.Contains(got.Message, test.why) {
				t.Errorf("merged = %t after %d updates, look = %+v; want it left open with no update, because %s", pull.merged, pull.updates, got, test.why)
			}
		})
	}
}

func TestLookComparesTheHeadThatItMerges(t *testing.T) {
	watch := Watch{Since: start, Head: "sha1"}
	github := func(comparison forge.Comparison, err error) *fakeGitHub {
		return &fakeGitHub{views: []forge.PullRequest{open("sha1", forge.MergeReady)}, checks: [][]forge.Check{passed}, comparison: comparison, compareErr: err}
	}
	for _, test := range []struct {
		name       string
		comparison forge.Comparison
		updates    int
	}{
		{"nothing is removed", forge.Comparison{Ahead: 2, Behind: 3}, 0},
		{"the branch has the whole base", forge.Comparison{Ahead: 2, Merges: true, Removed: true, Incomplete: true}, 0},
		{"a path is gone", forge.Comparison{Ahead: 2, Behind: 3, Removed: true}, 1},
		{"the branch has a merge commit", forge.Comparison{Ahead: 2, Behind: 3, Merges: true}, 1},
		{"the forge left something out", forge.Comparison{Ahead: 2, Behind: 3, Incomplete: true}, 1},
	} {
		pull := github(test.comparison, nil)
		got := look(t, pull, watch, start)
		if pull.updates != test.updates || len(pull.merged) != 1-test.updates || (got.Outcome == Merged) != (test.updates == 0) {
			t.Errorf("%s: %d updates, merged %q, look %+v; want %d updates", test.name, pull.updates, pull.merged, got, test.updates)
		}
		if !slices.Equal(pull.compared, []string{"sha1"}) {
			t.Errorf("%s: compared %q, want the head that may merge, once", test.name, pull.compared)
		}
	}

	pull := github(forge.Comparison{Ahead: 1, Behind: 1, Removed: true}, nil)
	if got := look(t, pull, Watch{Since: start, Head: "sha1", Updates: maxBranchUpdates}, start); got.Outcome != LeftOpen || pull.updates != 0 || len(pull.merged) != 0 {
		t.Errorf("after the last update: %d updates, merged %q, look %+v; want it left open", pull.updates, pull.merged, got)
	}

	pull = github(forge.Comparison{}, forge.Classify(forge.Transient, errors.New("bad gateway")))
	if got, err := LookOnce(t.Context(), pull, watch, start); !forge.IsTransient(err) || got.Outcome != Waiting || len(pull.merged)+pull.updates != 0 {
		t.Errorf("no answer now: look %+v, %v, merged %q; want to wait", got, err, pull.merged)
	}
	pull = github(forge.Comparison{}, forge.Classify(forge.Permanent, errors.New("no comparison")))
	if got := look(t, pull, watch, start); got.Outcome != LeftOpen || !strings.Contains(got.Message, "no comparison") || len(pull.merged)+pull.updates != 0 {
		t.Errorf("no answer at all: look %+v, merged %q; want it left open with the reason", got, pull.merged)
	}
}

func TestABlockedMergeWaitsBeforeAPersonHearsOfIt(t *testing.T) {
	blockedFor := func(checks ...[]forge.Check) *fakeGitHub {
		return &fakeGitHub{views: []forge.PullRequest{open("sha1", forge.MergeBlocked)}, checks: checks, comparison: forge.Comparison{Ahead: 1, Behind: 1, Removed: true}}
	}
	waits := func(pull *fakeGitHub, watch Watch, at time.Duration) Watch {
		t.Helper()
		got := look(t, pull, watch, start.Add(at))
		if got.Outcome != Waiting || pull.updates+len(pull.merged) != 0 {
			t.Fatalf("look at %s = %+v after %d updates, merged %q; want to wait with no update", at, got, pull.updates, pull.merged)
		}
		return got.Watch
	}
	first := Watch{Since: start, Head: "sha1"}

	pull := blockedFor(passed)
	watch := waits(pull, waits(pull, first, 0), StartGrace-time.Second)
	if got := look(t, pull, watch, start.Add(StartGrace)); got.Outcome != LeftOpen || pull.updates+len(pull.merged) != 0 || !strings.Contains(got.Message, "GitHub blocks the merge") {
		t.Errorf("blocked the whole time: look %+v after %d updates, merged %q; want it left open with the reason", got, pull.updates, pull.merged)
	}

	pull = blockedFor(passed)
	watch = waits(pull, first, 0)
	pull.views[0].MergeState = forge.MergeReady
	if got := look(t, pull, watch, start.Add(time.Hour)); got.Outcome != Waiting || pull.updates != 1 {
		t.Errorf("blocked once: look %+v after %d updates; want the update of the branch", got, pull.updates)
	}

	pull = blockedFor(passed, running, passed)
	watch = waits(pull, waits(pull, first, 0), time.Minute)
	waits(pull, watch, time.Hour)
}

// noAnswer keeps the watch as the control plane does, through JSON, so each look can follow a restart.
func noAnswer(t *testing.T, pull *fakeGitHub, watch Watch, at time.Duration) Look {
	t.Helper()
	kept, err := json.Marshal(watch)
	if err != nil {
		t.Fatal(err)
	}
	var read Watch
	if err := json.Unmarshal(kept, &read); err != nil {
		t.Fatal(err)
	}
	got, err := LookOnce(t.Context(), pull, read, start.Add(at))
	if (err != nil) != (got.Outcome == Waiting) {
		t.Fatalf("look at %s = %+v, %v; want an error with each wait, for the next look to come later", at, got, err)
	}
	if len(pull.merged)+pull.updates != 0 {
		t.Fatalf("look at %s: merged %q after %d updates", at, pull.merged, pull.updates)
	}
	return got
}

func TestAPersonMergesWhenTheForgeNeverShowsWhatTheMergeChanges(t *testing.T) {
	badGateway := forge.Classify(forge.Transient, errors.New("bad gateway"))
	for name, test := range map[string]struct {
		pull  fakeGitHub
		watch Watch
	}{
		"no comparison": {fakeGitHub{compareErr: badGateway}, Watch{Since: start, Head: "sha1"}},
		"no diff":       {fakeGitHub{diffErr: badGateway}, Watch{Since: start, Head: "sha1"}},
		"no diff of an update": {fakeGitHub{diffErr: badGateway, parents: map[string][]string{"sha1": {"sha0", "base"}}, base: []string{"base"}},
			Watch{Since: start, Head: "sha0", OldHead: "sha0", Updates: 1}},
		"no comparison for a flaky check": {fakeGitHub{compareErr: badGateway}, RerunFlaky(Watch{Since: start, Head: "sha1"}, failedTest, flaky)},
		"no diff for a flaky check":       {fakeGitHub{diffErr: badGateway}, RerunFlaky(Watch{Since: start, Head: "sha1"}, failedTest, flaky)},
	} {
		t.Run(name, func(t *testing.T) {
			pull := test.pull
			pull.views, pull.checks = []forge.PullRequest{open("sha1", forge.MergeReady)}, [][]forge.Check{passed}
			got := noAnswer(t, &pull, test.watch, 0)
			got = noAnswer(t, &pull, got.Watch, StartGrace-time.Second)
			if got.Outcome != Waiting {
				t.Fatalf("early look = %+v; want to wait", got)
			}
			got = noAnswer(t, &pull, got.Watch, StartGrace)
			if got.Outcome != LeftOpen || !strings.Contains(got.Message, "bad gateway") {
				t.Fatalf("look = %+v; want it left open with the reason", got)
			}
		})
	}
}

func TestAnErrorOfTheForgeThatGoesAwayEndsNothing(t *testing.T) {
	github := &fakeGitHub{views: []forge.PullRequest{open("sha1", forge.MergeReady)}, checks: [][]forge.Check{passed}}
	fails := func(watch Watch, at time.Duration) Watch {
		t.Helper()
		github.compareErr = forge.Classify(forge.Transient, errors.New("bad gateway"))
		got := noAnswer(t, github, watch, at)
		if got.Outcome != Waiting {
			t.Fatalf("look at %s = %+v; want to wait", at, got)
		}
		github.compareErr = nil
		return got.Watch
	}
	watch := fails(Watch{Since: start, Head: "sha1"}, 0)
	github.checks = [][]forge.Check{running}
	got := look(t, github, watch, start.Add(time.Minute))
	github.checks = [][]forge.Check{passed}
	watch = fails(got.Watch, time.Hour)
	if got := look(t, github, watch, start.Add(2*time.Hour)); got.Outcome != Merged {
		t.Fatalf("look = %+v; want a merge", got)
	}
}
