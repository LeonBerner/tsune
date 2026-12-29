package forgetest

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
)

type CompareHost interface {
	FolderHost
	// AddPullInto opens one more pull request from head, into base. The branch
	// keeps the pull requests that it has.
	AddPullInto(head, base string, state forge.PRState) int
	// AllowOnlyRebase makes a rebase the only way to merge.
	AllowOnlyRebase()
}

// HostWithNoFiles is a forge that does not list the files of a comparison. It may answer Incomplete for a
// branch that is behind.
type HostWithNoFiles interface{ ListsNoComparedFiles() }

// CompareContract is a part of Contract. The forge of this package keeps it too.
func CompareContract(t *testing.T, newHost func(t *testing.T) CompareHost) {
	t.Helper()
	t.Run("CompareSaysHowACommitAndTheBaseBranchDiffer", func(t *testing.T) { compareCases(t, newHost(t)) })
	t.Run("CompareNeverLeavesOutAPartOfALongListInSilence", func(t *testing.T) { compareLongLists(t, newHost(t)) })
	t.Run("CompareReadsWhetherTheForgeCanOnlyRebase", func(t *testing.T) { compareMethods(t, newHost(t)) })
	t.Run("CompareTellsAMissingCommitFromAForgeThatDoesNotAnswer", func(t *testing.T) { compareErrors(t, newHost(t)) })
}

// Compare reads a Comparison from a repository on disk with Git alone.
func Compare(t *testing.T, directory, base, head string) forge.Comparison {
	t.Helper()
	count := func(args ...string) int {
		t.Helper()
		number, err := strconv.Atoi(Git(t, directory, append([]string{"rev-list", "--count"}, args...)...))
		if err != nil {
			t.Fatal(err)
		}
		return number
	}
	found := forge.Comparison{
		Base:  Git(t, directory, "rev-parse", base+"^{commit}"),
		Ahead: count(base + ".." + head), Behind: count(head + ".." + base),
		Merges: count("--merges", base+".."+head) > 0,
	}
	for _, common := range strings.Fields(Git(t, directory, "merge-base", "--all", base, head)) {
		for _, side := range []string{base, head} {
			if Git(t, directory, "diff-tree", "-r", "--ignore-submodules=none", "--no-renames", "--diff-filter=D", "--name-only", common, side) != "" {
				found.Removed = true
			}
		}
	}
	return found
}

func compareScript(t *testing.T, directory, script string) {
	t.Helper()
	command := exec.Command("sh", "-ec", `
git() { command git -c user.name=F -c user.email=f@example.test -c core.ignoreCase=false "$@"; }
commit() { git add --all; git commit --quiet --allow-empty -m "$1"; }
`+script)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func compareCases(t *testing.T, h CompareHost) {
	const alone = "echo base > base.txt; commit Base; git switch --quiet job; echo job > job.txt; commit Job"
	cases := []struct {
		name, script string
		want         forge.Comparison
	}{
		{"the head has each commit of the base", "git switch --quiet job; echo job > job.txt; commit Job; commit Again", forge.Comparison{Ahead: 2}},
		{"the head is on the base", "commit Base", forge.Comparison{Behind: 1}},
		{"each side added and changed files", "echo base >> conf/a.txt; " + alone + "; echo job >> conf/b.txt; commit Again", forge.Comparison{Ahead: 2, Behind: 1}},
		{"a file became a link", "ln -sf conf old.txt; chmod +x conf/a.txt; " + alone, forge.Comparison{Ahead: 1, Behind: 1}},
		{"the head removed a file", alone + "; git rm --quiet old.txt; commit Remove", forge.Comparison{Ahead: 2, Behind: 1, Removed: true}},
		{"the base removed a file", "git rm --quiet old.txt; " + alone, forge.Comparison{Ahead: 1, Behind: 1, Removed: true}},
		{"the base moved a file", "git mv old.txt new.txt; " + alone, forge.Comparison{Ahead: 1, Behind: 1, Removed: true}},
		{"the base gave a file another letter case", alone + "; git switch --quiet $base; git update-index --add --cacheinfo 100644,$(git rev-parse HEAD:old.txt),OLD.txt; " +
			"git update-index --force-remove old.txt; git commit --quiet -m Case; rm old.txt", forge.Comparison{Ahead: 1, Behind: 2, Removed: true}},
		{"a file became a folder", "git rm --quiet old.txt; mkdir old.txt; echo in > old.txt/in.txt; " + alone, forge.Comparison{Ahead: 1, Behind: 1, Removed: true}},
		{"the head has a merge of the base", alone + "; git merge --quiet --no-edit $base; git switch --quiet $base; commit More", forge.Comparison{Ahead: 2, Behind: 1, Merges: true}},
		{"a merge of the base left out a file", "git switch --quiet job; echo more > more.txt; commit More; git switch --quiet $base; " +
			"commit Base; git merge --quiet --no-edit -s ours job; git switch --quiet job; echo job > job.txt; commit Job", forge.Comparison{Ahead: 1, Behind: 2, Removed: true}},
	}
	remote, work := newRemote(t)
	compareScript(t, work, "mkdir conf; for file in old.txt conf/a.txt conf/b.txt; do echo $file > $file; done; commit Start; git tag start")
	heads, numbers := make([]string, len(cases)), make([]int, len(cases))
	for i, test := range cases {
		base, head := fmt.Sprintf("base-%d", i), fmt.Sprintf("tsune/j_%d", i)
		compareScript(t, work, "base="+base+"; git switch --quiet --discard-changes --force-create job start; git switch --quiet --create $base start\n"+test.script+"\ngit branch "+head+" job")
		heads[i] = Git(t, work, "rev-parse", head)
		cases[i].want.Base = Git(t, work, "rev-parse", base)
	}
	Git(t, work, "push", "--quiet", remote, "--all")
	h.SetRemote(remote)
	for i := range cases {
		numbers[i] = h.AddPullInto(fmt.Sprintf("tsune/j_%d", i), fmt.Sprintf("base-%d", i), forge.PROpen)
	}
	for i, test := range cases {
		got, err := h.Forge().Compare(t.Context(), h.Repo(), numbers[i], heads[i])
		if got.Behind == 0 {
			got.Merges, got.Removed, got.Incomplete = false, false, false
		}
		if _, ok := h.(HostWithNoFiles); ok && got.Behind > 0 && got.Incomplete {
			got.Merges, got.Removed, got.Incomplete = test.want.Merges, test.want.Removed, false
		}
		if err != nil || got != test.want {
			t.Errorf("%s: Compare = %+v, %v; want %+v", test.name, got, err, test.want)
		}
	}
	first := Git(t, work, "rev-parse", heads[0]+"~1")
	if got, err := h.Forge().Compare(t.Context(), h.Repo(), numbers[0], first); err != nil || got.Ahead != 1 {
		t.Errorf("Compare of an older commit of the branch = %+v, %v; want 1 commit ahead", got, err)
	}
}

func compareLongLists(t *testing.T, h CompareHost) {
	remote, work := newRemote(t)
	compareScript(t, work, `
commits() { i=0; while [ $i -lt 260 ]; do i=$((i + 1)); printf 'commit refs/heads/%s\ncommitter F <f@example.test> 1900000000 +0000\ndata 0\n' $1; [ $i -gt 1 ] || printf 'from refs/heads/%s^0\n' $1; done | git fast-import --quiet; }
files() { mkdir many; i=1000; while [ $i -lt 1310 ]; do i=$((i + 1)); echo $i > many/$i; done; }
echo z > z.txt; commit Start
git switch --quiet -c side; commit Side
git switch --quiet -c tsune/j_1 main; commit Job; git merge --quiet --no-edit side; git switch --quiet main; commits tsune/j_1
git switch --quiet -c tsune/j_2 main; commit Job
git switch --quiet -c moved main; files; git mv z.txt zz.txt; commit Move
git switch --quiet -c tsune/j_3 main; files; git mv z.txt zz.txt; commit Move
git switch --quiet main; commit Base`)
	Git(t, work, "push", "--quiet", remote, "--all")
	h.SetRemote(remote)
	merges, moved := h.AddPullInto("tsune/j_1", "main", forge.PROpen), h.AddPullInto("tsune/j_2", "moved", forge.PROpen)
	moves := h.AddPullInto("tsune/j_3", "main", forge.PROpen)
	got, err := h.Forge().Compare(t.Context(), h.Repo(), merges, Git(t, work, "rev-parse", "tsune/j_1"))
	if err != nil || got.Ahead != 263 || got.Behind != 1 || !got.Merges && !got.Incomplete {
		t.Errorf("Compare of 263 commits with an early merge = %+v, %v; want the merge, or an incomplete answer", got, err)
	}
	got, err = h.Forge().Compare(t.Context(), h.Repo(), moved, Git(t, work, "rev-parse", "tsune/j_2"))
	if err != nil || got.Ahead != 1 || got.Behind != 1 || !got.Removed && !got.Incomplete {
		t.Errorf("Compare with a base that has 311 changed files = %+v, %v; want the move, or an incomplete answer", got, err)
	}
	got, err = h.Forge().Compare(t.Context(), h.Repo(), moves, Git(t, work, "rev-parse", "tsune/j_3"))
	if err != nil || got.Ahead != 1 || got.Behind != 1 || !got.Removed && !got.Incomplete {
		t.Errorf("Compare of a commit with 311 changed files = %+v, %v; want the move, or an incomplete answer", got, err)
	}
}

func compareMethods(t *testing.T, h CompareHost) {
	repo := newRepository(t)
	base := repo.push("main")
	head := repo.push("tsune/j_1")
	h.SetRemote(repo.remote)
	number := h.AddPullInto("tsune/j_1", "main", forge.PROpen)
	if got, err := h.Forge().Compare(t.Context(), h.Repo(), number, head); err != nil || got != (forge.Comparison{Base: base, Ahead: 1}) {
		t.Errorf("Compare = %+v, %v; want 1 commit ahead", got, err)
	}
	h.AllowOnlyRebase()
	if got, err := h.Forge().Compare(t.Context(), h.Repo(), number, head); err != nil || got != (forge.Comparison{Base: base, Ahead: 1, RebaseOnly: true}) {
		t.Errorf("Compare where only a rebase is allowed = %+v, %v; want 1 commit ahead and RebaseOnly", got, err)
	}
}

func compareErrors(t *testing.T, h CompareHost) {
	repo := newRepository(t)
	head := repo.push("main")
	repo.push("tsune/j_1")
	h.SetRemote(repo.remote)
	number := h.AddPullInto("tsune/j_1", "main", forge.PROpen)
	if got, err := h.Forge().Compare(t.Context(), h.Repo(), number, strings.Repeat("0", 40)); !forge.IsNotFound(err) || got != (forge.Comparison{}) {
		t.Errorf("Compare of a missing commit = %+v, %v; want a not found", got, err)
	}
	h.FailLookups()
	if got, err := h.Forge().Compare(t.Context(), h.Repo(), number, head); !forge.IsTransient(err) || got != (forge.Comparison{}) {
		t.Errorf("Compare of a forge that does not answer = %+v, %v; want a transient error", got, err)
	}
}
