package runner

import (
	"maps"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func againstParents(commit contract.CommitChange) []contract.ParentChange {
	if len(commit.Parents) > 0 {
		return commit.Parents
	}
	return []contract.ParentChange{{Files: commit.Files}}
}

func treeAt(t *testing.T, repository, commit string) map[string]string {
	t.Helper()
	directory := t.TempDir()
	runTestShell(t, repository, "git archive "+commit+" | tar -x -C '"+directory+"'")
	return asTheGateShows(filesIn(t, directory))
}

// checkEachParent checks that the gate shows each commit that main does not have, and that its files
// are the difference to each parent.
func checkEachParent(t *testing.T, bare, repository string, checkpoint *runnerv1.Checkpoint) {
	t.Helper()
	change, trees := contract.ReadCheckpoint(checkpoint), map[string]map[string]string{}
	at := func(commit string) map[string]string {
		if trees[commit] == nil {
			trees[commit] = treeAt(t, repository, commit)
		}
		return maps.Clone(trees[commit])
	}
	listed := strings.Fields(runTestGit(t, bare, "rev-list", "main"))
	for _, commit := range change.Commits {
		listed = append(listed, commit.SHA)
	}
	if !slices.Contains(listed, checkpoint.HeadSHA) {
		t.Errorf("the gate does not show the last commit %s", checkpoint.HeadSHA)
	}
	for _, commit := range change.Commits {
		parents := strings.Fields(runTestGit(t, repository, "show", "-s", "--format=%P", commit.SHA))
		shown := againstParents(commit)
		if len(shown) != max(len(parents), 1) {
			t.Errorf("the gate shows %q against %d of its %d parents", commit.Subject, len(shown), len(parents))
			continue
		}
		for index, parent := range parents {
			if !slices.Contains(listed, parent) {
				t.Errorf("the gate does not show %s, a parent of %q", parent, commit.Subject)
			}
			if len(parents) > 1 && shown[index].SHA != parent {
				t.Errorf("the gate shows %q against %q, want its parent %s", commit.Subject, shown[index].SHA, parent)
			}
			tree := at(parent)
			applyShown(t, tree, shown[index].Files)
			checkSameFiles(t, commit.Subject+" against parent "+parent[:7], tree, at(commit.SHA))
		}
	}
	tree := at(checkpoint.HeadSHA)
	applyShown(t, tree, change.Uncommitted)
	checkSameFiles(t, "the uncommitted changes", tree, asTheGateShows(filesIn(t, repository)))
}

const (
	twoCommitsOnMain = "echo one > main.txt && git add -A && git commit -qm First && echo two > main.txt && echo new > new.txt"
	newerMain        = "git clone -q \"$(git remote get-url origin)\" \"$TSUNE_DIR/up\"\n(cd \"$TSUNE_DIR/up\" && %s && git add . && git commit -qm Newer && git push -q origin main)\nrm -rf \"$TSUNE_DIR/up\"\n"
	longMerge        = "git add -A && git commit -qm First && git switch -q -c side && for n in 1 2 3; do echo $n > side.txt && git add . && git commit -qm $n || exit 1; done && git switch -q main && git merge -q --no-ff -m Merge side && echo x > x"
	pullMain         = "git pull -q --no-rebase --no-edit origin main\n"
)

func onNewerMain(change string) string { return strings.Replace(newerMain, "%s", change, 1) }

func TestAChangeThatIsTooLargeSaysWhatToDo(t *testing.T) {
	bare := seedRemote(t, "", "")
	result, _ := run(t, stepsRequest(gateRepository{}.steps(bare, onNewerMain("seq 1 900000 > large.txt")+"echo x > x\n"+commitAll+pullMain)...))
	if result.State != StateFailed || !strings.Contains(result.Error, "maximum size") || !strings.Contains(result.Error, "checkout") {
		t.Fatalf("the run = %s %q, want it to say that the merge belongs in the checkout step", result.State, result.Error)
	}
}

func TestAGateChecksTheIDOfEachCommitOfItsBase(t *testing.T) {
	bare := seedRemote(t, "", twoCommitsOnMain)
	work := `for pack in .git/objects/pack/*.pack; do [ -f "$pack" ] || continue; mv "$pack" "$TSUNE_DIR/pack"; rm -f .git/objects/pack/*; git unpack-objects -q < "$TSUNE_DIR/pack"; done
base=$(git rev-parse origin/main)
git reset -q --hard origin/main~1
echo other > other.txt
` + commitAll + `git push -q origin HEAD:refs/heads/other
other=$(git cat-file commit "$base" | sed "s/^parent .*/parent $(git rev-parse HEAD)/" | git hash-object -t commit -w --stdin)
object() { echo ".git/objects/$(echo "$1" | cut -c1-2)/$(echo "$1" | cut -c3-)"; }
cp -f "$(object "$other")" "$(object "$base")"
echo x > x
` + commitAll
	repo := gateRepository{}
	first, _ := run(t, stepsRequest(repo.steps(bare, work)...))
	if first.State != StateFailed || first.FailedStep != "approve" || !strings.Contains(first.Error, "another ID") {
		var shown []string
		if first.Checkpoint != nil {
			for _, commit := range contract.ReadCheckpoint(first.Checkpoint).Commits {
				for _, file := range commit.Files {
					shown = append(shown, file.Path)
				}
			}
		}
		second, given := run(t, resumeAt(repo.steps(bare, "exit 99"), first.Checkpoint))
		t.Fatalf("the run to the gate = %s %q; the gate shows %q, and the next step (%s) gets %q", first.State, first.Error, shown, second.State, slices.Sorted(maps.Keys(filesIn(t, given.Directory))))
	}
}

func TestAGateNamesTheParentOnTheBaseBranch(t *testing.T) {
	const early = "git switch -q -c early main~1 && echo e > e.txt && git add . && git commit -qm Early && git push -q origin early && git switch -q main"
	for name, test := range map[string]struct {
		work string
		want []string
	}{
		"a merge of main":                      {"git merge -q --no-edit origin/main\n", []string{"", "main"}},
		"a merge that keeps nothing of main":   {"git merge -q -s ours -m Merge origin/main\n", []string{"", "main"}},
		"a merge into main":                    {"git switch -q --detach origin/main\ngit merge -q --no-ff --no-edit origin/early\n", []string{"main", ""}},
		"a commit that a step says is on main": {"git switch -q -c side\necho s > side.txt\n" + commitAll + "git update-ref refs/remotes/origin/main HEAD\ngit switch -q -\necho m > m.txt\n" + commitAll + "git merge -q --no-edit side\n", []string{"", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare := seedRemote(t, "", twoCommitsOnMain+" && git add . && git commit -qm Second && "+early+" && echo three > main.txt")
			repo := gateRepository{checkout: `git clone --quiet "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH" origin/early`, work: test.work}
			var got []string
			for _, commit := range contract.ReadCheckpoint(repo.saved(t, bare, "main")).Commits {
				for _, parent := range commit.Parents {
					got = append(got, parent.BaseBranch)
				}
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("the parents are on the base branches %q, want %q", got, test.want)
			}
		})
	}
}
