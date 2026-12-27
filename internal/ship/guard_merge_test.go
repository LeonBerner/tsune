package ship

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

const halfMerged = `
git switch -qc side; echo side > side.txt; git add .; git commit -qm Side
git switch -q tsune/j_1; echo job > job.txt; git add .; git commit -qm Job
git merge -q --no-ff --no-commit side
`

const newerBase = `
git switch -q main; %s
git add -A; git commit -qm Base; git push -q origin main; git switch -q tsune/j_1
echo job > job.txt; git add .; git commit -qm Job
`

func changedRepo(t *testing.T, script string) string {
	t.Helper()
	repo := guardRepo(t)
	if output, err := gittest.Shell(t, repo, script, "SECRET="+leakedToken); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return repo
}

func TestTheGuardFindsASecretThatOnlyAMergeAdds(t *testing.T) {
	const undo = "\ngit tag leak; git rm -q dev.env; git commit -qm Undo\n"
	for _, test := range []struct{ name, script, place string }{
		{"in a new file", halfMerged + `echo "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:1"},
		{"in a file that both sides changed", `
git switch -qc side; echo side > dev.env; git add .; git commit -qm Side
git switch -q tsune/j_1; echo job > dev.env; git add .; git commit -qm Job
git merge -q side > /dev/null || true
printf 'job\nside\n%s\n' "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:3"},
		{"in a file that one side changed", `
git switch -qc side; echo side > side.txt; git add .; git commit -qm Side
git switch -q tsune/j_1; echo job > dev.env; git add .; git commit -qm Job
git merge -q --no-ff --no-commit side; echo "$SECRET" >> dev.env; git add .; git commit -qm Merge` + undo, "dev.env:2"},
		{"in a file that is not text", halfMerged + `printf 'a\0b\n%s\n' "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:2"},
		{"in a file that the repository calls binary", `printf 'dev.env -diff\n' > .gitattributes; git add .; git commit -qm Attributes
` + halfMerged + `echo "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:1"},
		{"in a line that looks like a header", halfMerged + `printf -- '+ b/other.env\n@@ -1 +1 @@\n%s\n' "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:3"},
		{"in a merge of some branches", `
for n in a b c; do git switch -qc $n main; echo $n > $n.txt; git add .; git commit -qm $n; done
git switch -q tsune/j_1; git merge -q --no-edit a b c; echo "$SECRET" > dev.env; git add .; git commit -q --amend -m Merge` + undo, "dev.env:1"},
		{"in a merge that keeps the files of one side", `
git switch -qc side; echo side > side.txt; git add .; git commit -qm Side
git switch -q tsune/j_1; echo job > job.txt; git add .; git commit -qm Job
git merge -q --no-edit -s ours side; echo "$SECRET" > dev.env; git add .; git commit -q --amend -m Merge` + undo, "dev.env:1"},
		{"in a merge with work that has no common start", `
git switch -q --orphan apart; echo apart > apart.txt; git add .; git commit -qm Apart
git switch -q tsune/j_1; git merge -q --no-commit --allow-unrelated-histories apart
echo "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:1"},
		{"in a merge of the base branch", strings.Replace(newerBase, "%s", `echo base > base.txt`, 1) + `
git merge -q --no-ff --no-commit main; echo "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo, "dev.env:1"},
		{"in a merge below another merge", `
git switch -qc deep; echo deep > deep.txt; git add .; git commit -qm Deep; git switch -qc side main` + strings.ReplaceAll(halfMerged, "git switch -qc side", "git switch -q side") + `
git merge --abort; git switch -q side; git merge -q --no-ff --no-commit deep; echo "$SECRET" > dev.env; git add .; git commit -qm Merge` + undo + `
git switch -q tsune/j_1; git merge -q --no-ff --no-edit side`, "dev.env:1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := changedRepo(t, test.script)
			wantFindings(t, findings(t, guardOf(repo, nil)), "adds what looks like a GitHub token at "+test.place+" in commit "+shortSHA(run(t, repo, "rev-parse", "leak")))
		})
	}
}

func TestASecretInAMergeThatStaysIsFoundOnce(t *testing.T) {
	repo := changedRepo(t, halfMerged+`echo "$SECRET" > dev.env; git add .; git commit -qm Merge`)
	wantFindings(t, findings(t, guardOf(repo, nil)), "adds what looks like a GitHub token at dev.env:1")
}

func TestAMergeAddsNothingThatAParentHas(t *testing.T) {
	base := func(change string) string { return strings.Replace(newerBase, "%s", change, 1) }
	const merge = "\ngit merge -q --no-ff --no-edit main\n"
	for _, test := range []struct{ name, script string }{
		{"a new file of the base", base(`echo "$SECRET" > dev.env`) + merge},
		{"a changed file of the base", base(`echo "KEY=$SECRET" >> old.env`) + merge},
		{"a file of the base with changes of both sides", `seq 1 20 > both.txt; git add .; git commit -qm Both; git switch -q main; git merge -q --ff-only tsune/j_1; git switch -q tsune/j_1
` + base(`echo "$SECRET" >> both.txt`) + `sed -i.old 's/^1$/one/' both.txt; rm both.txt.old; git commit -qam Edit` + merge},
		{"a file of the base that the job moved", `mkdir a; seq 1 20 > a/both.txt; git add .; git commit -qm Both; git switch -q main; git merge -q --ff-only tsune/j_1; git switch -q tsune/j_1
` + base(`echo "$SECRET" >> a/both.txt`) + `git mv a b; git commit -qm Move` + merge},
		{"a new file of the base in a folder that the job moved", `mkdir a; seq 1 20 > a/one.txt; seq 21 40 > a/two.txt; git add .; git commit -qm Both; git switch -q main; git merge -q --ff-only tsune/j_1; git switch -q tsune/j_1
` + base(`{ seq 41 60; echo "$SECRET"; } > a/three.txt`) + `git mv a b; git commit -qm Move
git -c merge.directoryRenames=true merge -q --no-ff --no-edit main; [ -e b/three.txt ]`},
		{"a conflict that keeps the line of the base", `echo A=1 > dev.env; git add .; git commit -qm Both; git switch -q main; git merge -q --ff-only tsune/j_1; git switch -q tsune/j_1
` + base(`echo "A=$SECRET" > dev.env`) + `echo A=2 > dev.env; git commit -qam Edit; git merge -q main > /dev/null || true; git checkout -q --theirs dev.env; git add .; git commit -qm Merge; [ "$(cat dev.env)" = "A=$SECRET" ]`},
		{"the files of the base only", base(`echo "$SECRET" > dev.env`) + `git merge -q --no-edit -s ours main; git read-tree -u --reset main; git commit -q --amend -m Merge`},
		{"the base and then the branch", base(`echo "$SECRET" > dev.env`) + `git switch -q --detach main; git merge -q --no-ff --no-edit tsune/j_1; git branch -qf tsune/j_1 HEAD; git switch -q tsune/j_1`},
		{"a secret that both sides have in other files", base(`cp old.env first.env`) + `git merge -q --no-edit main; git switch -q main; cp old.env second.env; git add .; git commit -qm Second; git push -q origin main
git switch -q tsune/j_1` + merge},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantFindings(t, findings(t, guardOf(changedRepo(t, test.script), nil)))
		})
	}
}

func TestAMergedCommitIsFoundInItsOwnCommitOnly(t *testing.T) {
	repo := changedRepo(t, `
git switch -qc side; echo "$SECRET" > dev.env; git add .; git commit -qm Leak; git tag leak
git switch -q tsune/j_1; echo job > job.txt; git add .; git commit -qm Job
git merge -q --no-ff --no-edit side; git rm -q dev.env; git commit -qm Undo`)
	wantFindings(t, findings(t, guardOf(repo, nil)), "adds what looks like a GitHub token at dev.env:1 in commit "+shortSHA(run(t, repo, "rev-parse", "leak")))
}
