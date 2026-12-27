package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const oldWorkflow = `
save() { mkdir -p "$(dirname "$1")"; echo "$2" > "$1"; git add .; git commit -qm "$3"; }
git switch -q main
save .github/workflows/ci.yml 'on: old' Old
git switch -qc side; save side.txt side Side
git switch -q main
save .github/workflows/ci.yml 'on: new' New
git tag start
save later.txt later Later
git tag later
git merge -q --no-ff --no-edit side
git push -q "$REMOTE" main
git update-ref refs/remotes/origin/main main
git switch -q -C tsune/j_1 start
save .github/workflows/ci.yml 'on: old' Work
save work.txt work More
`

func TestNoFileOfTheWorkspaceMovesTheStartOfTheChange(t *testing.T) {
	const cut = `git rev-parse later > "$(git rev-parse --git-path shallow)"`
	for _, test := range []struct{ name, script, want string }{
		{"nothing", oldWorkflow, protectedChange},
		{"an end of the history on the base", oldWorkflow + cut, protectedChange},
		{"an end of the history on the base, in a linked worktree", oldWorkflow + `git switch -q --detach; git worktree add -q ../linked tsune/j_1; ` + cut, protectedChange},
		{"an end of the history that the base and a commit of the job share", oldWorkflow + cut + `; git rev-parse HEAD >> .git/shallow`, protectedChange},
		{"an end of the history in the work", `
git switch -qc side; echo "$SECRET" > dev.env; git add .; git commit -qm Leak; git rm -q dev.env; git commit -qm Undo
git switch -q tsune/j_1; echo more > more.txt; git add .; git commit -qm More; git merge -q --no-ff --no-edit side
git rev-parse side > .git/shallow`, secretChange},
		{"an end of the history at the last commit", `echo "$SECRET" > dev.env; git add .; git commit -qm Leak; git rm -q dev.env; git commit -qm Undo; git rev-parse HEAD > .git/shallow`, secretChange},
		{"an end of the history that no commit has", oldWorkflow + `echo 1234567890123456789012345678901234567890 > .git/shallow`, protectedChange},
		{"a link to a file", oldWorkflow + `git rev-parse later > .git/cut; ln -s cut .git/shallow`, protectedChange},
		{"a file that is not a list", oldWorkflow + `echo none > .git/shallow`, protectedChange},
		{"a graft", oldWorkflow + `mkdir -p .git/info; git rev-parse later > .git/info/grafts`, protectedChange},
	} {
		for _, eval := range []bool{false, true} {
			t.Run(test.name+map[bool]string{true: ", in an eval job"}[eval], func(t *testing.T) {
				_, remote := pushStep(t)
				shell(t, test.script, "REMOTE="+remote, "SECRET="+strings.TrimSpace(stepSecretLine))
				if strings.Contains(test.script, "../linked") {
					t.Chdir("../linked")
				}
				if eval {
					base := runGitCLI(t, remote, "rev-parse", "main")
					t.Setenv(contract.BaseSHAEnv, base)
					t.Setenv(contract.BaseRefEnv, base)
				}
				before := forgeRefs(t, remote)
				code, stdout, stderr := push(t)
				requireNothingPushed(t, remote, before, code, stdout, stderr)
				if said := lastLine(stderr); !strings.Contains(said, test.want) && !strings.Contains(said, "pushed nothing") {
					t.Errorf("the last line is %q, want %q or that nothing was pushed", said, test.want)
				}
			})
		}
	}
}

func TestACommitOfTheHistoryCountsOnlyWithTheContentOfItsID(t *testing.T) {
	for form, swap := range map[string]func(t *testing.T, id, now string){
		"a file": func(t *testing.T, id, now string) { gittest.ObjectWithOtherContent(t, ".", id, now) },
		"a pack": func(t *testing.T, id, now string) { gittest.PackedObjectWithOtherContent(t, ".", id, now, false) },
	} {
		t.Run(form, func(t *testing.T) {
			_, remote := pushStep(t)
			shell(t, oldWorkflow, "REMOTE="+remote)
			before := forgeRefs(t, remote)
			swap(t, objectID(t, "later"), runGitCLI(t, ".", "commit-tree", "-m", "Later", "later^{tree}"))
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if said := lastLine(stderr); !strings.Contains(said, "pushed nothing") && !strings.Contains(said, protectedChange) {
				t.Errorf("the last line is %q, want %q or that nothing was pushed", said, protectedChange)
			}
		})
	}
}

func TestAShallowCloneIsCheckedAndPushed(t *testing.T) {
	const (
		work    = "\necho work > work.txt; git add .; git commit -qm Work\n"
		person  = "\ngit clone -q \"$ORIGIN\" ../person; cd ../person; echo base > .github/workflows/ci.yml; git commit -qam Person; git push -q origin main; cd ../work\n"
		onForge = `git clone -q "$ORIGIN" first; cd first; git switch -qc tsune/j_1; echo first > first.txt; git add .; git commit -qm First; echo second > first.txt; git commit -qam Second; git push -q origin tsune/j_1; cd ..; `
	)
	for _, test := range []struct{ name, base, setup string }{
		{"one commit", "main", `git clone -q --depth=1 "$URL" work; cd work` + jobBranch + work},
		{"one commit of the default branch", "", `git clone -q --depth=1 "$URL" work; cd work` + jobBranch + work},
		{"two commits", "main", `git clone -q --depth=2 "$URL" work; cd work` + jobBranch + work},
		{"a newer base", "main", `git clone -q --depth=1 "$URL" work; cd work` + jobBranch + work + person},
		{"a merge of a newer base", "main", `git clone -q --depth=1 "$URL" work; cd work` + jobBranch + work + person + `git fetch -q; git merge -q --no-edit refs/remotes/origin/main`},
		{"the branch of the job from an earlier run", "main", onForge + `git clone -q --depth=1 --no-single-branch --branch tsune/j_1 "$URL" work; cd work` + work},
		{"only the branch of the job from an earlier run", "main", onForge + `git clone -q --depth=1 --branch tsune/j_1 "$URL" work; cd work` + work},
		{"one commit with no files", "main", `git clone -q --depth=1 --filter=blob:none "$URL" work; cd work` + jobBranch + work + person},
		{"another base branch", "release/1.2", `git -C "$ORIGIN" branch release/1.2 main~1; git clone -q --depth=1 --branch release/1.2 "$URL" work; cd work; git switch -qc tsune/j_1` + work},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, origin, served := servedPush(t, "sha1", test.setup)
			t.Setenv(contract.BaseBranchEnv, test.base)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(test.base))
			if _, err := os.Stat(".git/shallow"); err != nil {
				t.Fatal(err)
			}
			requirePushed(t, origin, served, 2)
			if status := runGitCLI(t, ".", "status", "--porcelain"); status != "" {
				t.Errorf("the workspace changed: %s", status)
			}
			runGitCLI(t, ".", "log", "--oneline")
			commitFile(t, ".", ".github/workflows/ci.yml", "on: changed\n")
			before := forgeRefs(t, origin)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, origin, before, code, stdout, stderr)
			if !strings.Contains(stderr, protectedChange) {
				t.Errorf("stderr = %s, want %q", stderr, protectedChange)
			}
		})
	}
}

func TestAShallowCloneOfAnEvalJobGetsNothingNewer(t *testing.T) {
	_, origin, served := servedPush(t, "sha1", `git clone -q --depth=1 "$URL" work; cd work`+jobBranch+`echo work > work.txt; git add .; git commit -qm Work
git clone -q "$ORIGIN" ../person; cd ../person; echo later > later.txt; git add .; git commit -qm Later; git push -q origin main`)
	base := runGitCLI(t, ".", "rev-parse", "refs/remotes/origin/main")
	t.Setenv(contract.BaseSHAEnv, base)
	t.Setenv(contract.BaseRefEnv, base)
	requirePushed(t, origin, served, 2)
	later := runGitCLI(t, origin, "rev-parse", "main")
	if all := runGitCLI(t, ".", "cat-file", "--batch-all-objects", "--batch-check=%(objectname)"); later == base || strings.Contains(all, later) {
		t.Error("the workspace has a commit from after the base")
	}
}

func TestAForgeWithoutTheWholeHistoryGetsNoPush(t *testing.T) {
	control, origin, _ := servedPush(t, "sha1", `git clone -q --depth=1 "$URL" work; cd work`+jobBranch+`echo work > work.txt; git add .; git commit -qm Work`)
	first := runGitCLI(t, origin, "rev-parse", "main~1")
	if output, err := gittest.Shell(t, origin, `rm -f "objects/$(echo "$ID" | cut -c 1-2)/$(echo "$ID" | cut -c 3-)"; ! git cat-file -e "$ID"`, "ID="+first); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	code, stdout, stderr := push(t)
	if said := lastLine(stderr); code == 0 || code == exitCodeWithoutWork || !strings.Contains(said, "pushed nothing") {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want that nothing was pushed", code, stdout, stderr)
	}
	if patch := savedChange(t, control); !strings.Contains(patch, "b/work.txt") {
		t.Errorf("the work is not saved as a patch: %q", patch)
	}
}
