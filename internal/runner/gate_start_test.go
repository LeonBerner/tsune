package runner

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func startAt(t *testing.T, repository, commit string, behind int) *runnerv1.WorkStart {
	t.Helper()
	return &runnerv1.WorkStart{BaseBranch: "main", SHA: runTestGit(t, repository, "rev-parse", commit), Behind: behind}
}

func checkStart(t *testing.T, got, want *runnerv1.WorkStart) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the work starts at %+v, want %+v", got, want)
	}
}

func TestAGateShowsWhereTheWorkStarts(t *testing.T) {
	const shallow = `git clone --quiet --depth=3 "file://$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`
	older := func(commit string, behind int) func(*testing.T, string) *runnerv1.WorkStart {
		return func(t *testing.T, bare string) *runnerv1.WorkStart { return startAt(t, bare, commit, behind) }
	}
	for name, test := range map[string]struct {
		gateRepository
		want func(*testing.T, string) *runnerv1.WorkStart
	}{
		"an older main":                          {gateRepository{base: twoCommitsOnMain, work: "git reset -q --hard origin/main~1\n"}, older("main~1", 1)},
		"commits on an old main":                 {gateRepository{base: twoCommitsOnMain, work: "git reset -q --hard origin/main~1\necho x > x\n" + commitAll}, older("main~1", 1)},
		"an older main in a shallow clone":       {gateRepository{checkout: shallow, base: longMerge, work: "git reset -q --hard origin/main~2\n"}, older("main~2", 0)},
		"an older main that a shallow clone has": {gateRepository{checkout: shallow, base: longMerge, work: "git reset -q --hard origin/main~1\n"}, older("main~1", 1)},
		"an older main and merges":               {gateRepository{base: longMerge, work: "git reset -q --hard origin/main~2\n"}, older("main~2", 5)},
		"a history of its own": {gateRepository{base: twoCommitsOnMain, work: "git switch -q --orphan pages\necho page > index.html\n" + commitAll}, func(*testing.T, string) *runnerv1.WorkStart {
			return &runnerv1.WorkStart{BaseBranch: "main"}
		}},
		"the tip of main":          {gateRepository{base: twoCommitsOnMain, work: "echo x > x\n" + commitAll}, nil},
		"nothing changed":          {gateRepository{base: twoCommitsOnMain, work: "true\n"}, nil},
		"a merge that has the tip": {gateRepository{base: twoCommitsOnMain, work: "git reset -q --hard origin/main~1\necho x > x\n" + commitAll + "git merge -q -s ours -m Merge origin/main\n"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare := seedRemote(t, "", test.base)
			var want *runnerv1.WorkStart
			if test.want != nil {
				want = test.want(t, bare)
			}
			checkStart(t, test.saved(t, bare, "main").Start, want)
		})
	}
}

func TestAJobThatNamesNoBaseBranchHasOnlyTheDefaultBranchOfTheForgeAsItsBase(t *testing.T) {
	bare := seedRemote(t, "", "")
	for name, checkout := range map[string]string{
		"no default branch":                           `git clone --quiet "$REMOTE" . && git remote set-head origin --delete && git rev-parse --quiet --verify refs/remotes/origin/main`,
		"the branch of the job as the default branch": `git clone --quiet "$REMOTE" . && git update-ref refs/remotes/origin/tsune/j_1 HEAD && git remote set-head origin tsune/j_1`,
		"a default branch with no name":               `git clone --quiet "$REMOTE" . && git remote set-head origin --delete && git update-ref refs/remotes/origin/HEAD HEAD`,
	} {
		t.Run(name, func(t *testing.T) {
			repository := gateRepository{checkout: strings.ReplaceAll(checkout, "$REMOTE", "file://"+bare)}
			if base := repository.saved(t, bare, "").BaseRef; base != "" {
				t.Errorf("the base is %q, want none", base)
			}
		})
	}
}

func TestALaterGateComparesTheWorkWithTheMainOfItsOwnRun(t *testing.T) {
	for name, test := range map[string]struct {
		checkout string
		behind   int
	}{
		"a whole clone":   {"", 1},
		"a shallow clone": {`git clone --quiet --depth=1 "file://$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`, 0},
	} {
		t.Run(name, func(t *testing.T) { laterGate(t, test.checkout, test.behind) })
	}
}

func TestALaterGateShowsWhatAnotherBaseLeftOut(t *testing.T) {
	bare := seedRemote(t, "", twoCommitsOnMain)
	runTestShell(t, bare, "git branch develop main~1 && git symbolic-ref HEAD refs/heads/develop")
	onlyOnMain := runTestGit(t, bare, "rev-parse", "main")
	steps := gateRepository{}.steps(bare, "git reset -q --hard origin/main\necho x > x\n"+commitAll)
	steps = append(steps, runnerv1.Step{Name: "again", Gate: &runnerv1.Gate{Message: "Go on?"}}, runnerv1.Step{Name: "last", Run: "true"})
	shows := func(request runnerv1.RunRequest) (*runnerv1.Checkpoint, bool) {
		t.Helper()
		done, _ := runWithForge(t, request, bare)
		if done.State != StateWaiting {
			t.Fatalf("the run to the gate = %s %q", done.State, done.Error)
		}
		return done.Checkpoint, slices.ContainsFunc(contract.ReadCheckpoint(done.Checkpoint).Commits, func(commit contract.CommitChange) bool { return commit.SHA == onlyOnMain })
	}
	first := stepsRequest(steps...)
	first.BaseBranch = "main"
	saved, shown := shows(first)
	if shown {
		t.Fatal("the first gate shows the commit of its own base")
	}
	if _, shown = shows(resumeAt(steps, saved)); !shown {
		t.Error("the later gate has another base and leaves out the commit")
	}
}

func laterGate(t *testing.T, checkout string, behind int) {
	t.Helper()
	bare := seedRemote(t, "", "")
	steps := gateRepository{checkout: checkout}.steps(bare, "echo x > x\n"+commitAll)
	steps = append(steps, runnerv1.Step{Name: "again", Gate: &runnerv1.Gate{Message: "Go on?"}}, runnerv1.Step{Name: "last", Run: "true"})
	first, _ := runWithForge(t, stepsRequest(steps...), bare)
	if first.State != StateWaiting {
		t.Fatalf("the run to the first gate = %s %q", first.State, first.Error)
	}
	checkStart(t, first.Checkpoint.Start, nil)
	want := startAt(t, bare, "main", behind)
	runTestShell(t, t.TempDir(), "git clone -q '"+bare+"' . && echo n > n.txt && git add . && git commit -qm Newer && git push -q origin main")
	second, _ := runWithForge(t, resumeAt(steps, first.Checkpoint), bare)
	if second.State != StateWaiting {
		t.Fatalf("the run to the second gate = %s %q", second.State, second.Error)
	}
	checkStart(t, second.Checkpoint.Start, want)
}
