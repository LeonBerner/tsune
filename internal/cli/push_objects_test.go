package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	secretChange    = "adds what looks like the value of MY_API_KEY"
	protectedChange = "changes protected path .github/workflows/ci.yml"
)

func baseHas(t *testing.T, remote, name, body string) {
	t.Helper()
	runGitCLI(t, ".", "switch", "--quiet", "main")
	commitFile(t, ".", name, body)
	runGitCLI(t, ".", "push", "--quiet", remote, "main")
	runGitCLI(t, ".", "switch", "--quiet", "--no-track", "-C", "tsune/j_1", "main")
}

func objectID(t *testing.T, name string) string {
	t.Helper()
	return runGitCLI(t, ".", "rev-parse", "--verify", name)
}

func TestAnObjectOfTheComparisonCountsOnlyWithTheContentOfItsID(t *testing.T) {
	for _, test := range []struct {
		name, want string
		work       func(t *testing.T, remote string) (id, now string)
	}{
		{"a file of the base", secretChange, func(t *testing.T, remote string) (id, now string) {
			baseHas(t, remote, "dev.env", "A=1\n")
			commitFile(t, ".", "dev.env", "A=2\n"+stepSecretLine)
			return objectID(t, "main:dev.env"), objectID(t, "HEAD:dev.env")
		}},
		{"a file of the base that the change moves", secretChange, func(t *testing.T, remote string) (id, now string) {
			baseHas(t, remote, "old.env", "A=1\n")
			runGitCLI(t, ".", "rm", "--quiet", "old.env")
			commitFile(t, ".", "new.env", strings.Repeat("A=1\n", 20)+stepSecretLine)
			commitFile(t, ".", "other.env", strings.Repeat("A=1\n", 19)+stepSecretLine)
			id, now = objectID(t, "main:old.env"), objectID(t, "HEAD:other.env")
			runGitCLI(t, ".", "reset", "--quiet", "--hard", "HEAD~1")
			return id, now
		}},
		{"a file that a later commit changes back", secretChange, func(t *testing.T, remote string) (id, now string) {
			baseHas(t, remote, "dev.env", "A=1\n")
			commitFile(t, ".", "dev.env", "A=2\n"+stepSecretLine)
			id, now = objectID(t, "main:dev.env"), objectID(t, "HEAD:dev.env")
			commitFile(t, ".", "dev.env", "A=2\n")
			return id, now
		}},
		{"the folder of the base", protectedChange, func(t *testing.T, remote string) (id, now string) {
			baseHas(t, remote, "work.txt", "base\n")
			commitFile(t, ".", "docs/copy/workflows/ci.yml", "on: push\n")
			runGitCLI(t, ".", "push", "--quiet", remote, "HEAD:refs/heads/docs")
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			shell(t, `
git read-tree --index-output=.git/other main
export GIT_INDEX_FILE=.git/other
git read-tree --prefix=.github/ HEAD:.github
git update-ref refs/tsune-test/tree "$(git write-tree)"
`)
			return objectID(t, "main^{tree}"), objectID(t, "refs/tsune-test/tree")
		}},
		{"a folder below the top of the base", protectedChange, func(t *testing.T, remote string) (id, now string) {
			baseHas(t, remote, ".github/workflows/old.yml", "on: old\n")
			commitFile(t, ".", "docs/copy/old.yml", "on: old\n")
			commitFile(t, ".", "docs/copy/ci.yml", "on: push\n")
			runGitCLI(t, ".", "push", "--quiet", remote, "HEAD:refs/heads/docs")
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			return objectID(t, "main:.github/workflows"), objectID(t, "HEAD:.github/workflows")
		}},
		{"a commit that the forge has", protectedChange, func(t *testing.T, remote string) (id, now string) {
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			head := objectID(t, "HEAD")
			runGitCLI(t, ".", "push", "--quiet", remote, "HEAD:refs/heads/other")
			return head, runGitCLI(t, ".", "commit-tree", "-p", "HEAD~1", "-m", "Change", "HEAD~1^{tree}")
		}},
		{"a folder that the forge has", protectedChange, func(t *testing.T, remote string) (id, now string) {
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			runGitCLI(t, ".", "push", "--quiet", remote, "HEAD:refs/heads/other")
			return objectID(t, "HEAD^{tree}"), objectID(t, "HEAD~1^{tree}")
		}},
		{"a file that the forge has", secretChange, func(t *testing.T, remote string) (id, now string) {
			commitFile(t, ".", "dev.env", stepSecretLine)
			runGitCLI(t, ".", "push", "--quiet", remote, "HEAD:refs/heads/other")
			id = objectID(t, "HEAD:dev.env")
			runGitCLI(t, ".", "commit", "--quiet", "--amend", "-m", "Another change")
			return id, objectID(t, "HEAD:work.txt")
		}},
	} {
		for form, swap := range map[string]func(t *testing.T, id, now string){
			"a file": func(t *testing.T, id, now string) { gittest.ObjectWithOtherContent(t, ".", id, now) },
			"a pack": func(t *testing.T, id, now string) { gittest.PackedObjectWithOtherContent(t, ".", id, now, false) },
			"some packs": func(t *testing.T, id, now string) {
				gittest.PackedObjectWithOtherContent(t, ".", id, now, true)
			},
		} {
			if form != "a file" && test.name != "a file of the base" {
				continue
			}
			t.Run(test.name+", in "+form, func(t *testing.T) {
				_, remote := pushStep(t)
				id, now := test.work(t, remote)
				before := forgeRefs(t, remote)
				swap(t, id, now)
				code, stdout, stderr := push(t)
				requireNothingPushed(t, remote, before, code, stdout, stderr)
				said := lastLine(stderr)
				if held := strings.Contains(said, "Push held: ") && strings.Contains(said, test.want); !held && !strings.Contains(said, "pushed nothing") {
					t.Errorf("the last line is %q, want that nothing was pushed or %q", said, test.want)
				}
			})
		}
	}
}

func TestARefusalForAnObjectKeepsTheWorkAndCannotBeAllowed(t *testing.T) {
	control, remote := pushStep(t)
	t.Setenv(contract.PushAllowedByEnv, "ana")
	baseHas(t, remote, "dev.env", "A=1\n")
	commitFile(t, ".", "dev.env", "A=2\n"+stepSecretLine)
	commitFile(t, ".", "work.txt", "work\n")
	before := forgeRefs(t, remote)
	id := objectID(t, "main:dev.env")
	gittest.ObjectWithOtherContent(t, ".", id, objectID(t, "HEAD:dev.env"))
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	said := lastLine(stderr)
	for _, want := range []string{"pushed nothing", "could not be checked", "object " + id[:7] + " is not genuine", contract.PatchFile} {
		if !strings.Contains(said, want) {
			t.Errorf("the last line is %q, want %q in it", said, want)
		}
	}
	if patch := savedChange(t, control); !strings.Contains(patch, "b/work.txt") {
		t.Errorf("the work is not saved as a patch: %q", patch)
	}
	if strings.Contains(stdout+stderr, strings.TrimPrefix(strings.TrimSpace(stepSecretLine), "KEY=")) {
		t.Errorf("the output shows the secret:\n%s%s", stdout, stderr)
	}
}

const jobBranch = "\ngit switch -q --no-track -c tsune/j_1 refs/remotes/origin/main\n"

func servedPush(t *testing.T, format, setup string) (control, origin string, served *gittest.Forge) {
	t.Helper()
	root := t.TempDir()
	origin = filepath.Join(root, "origin.git")
	if output, err := gittest.Shell(t, root, `
git init -q --bare --initial-branch=main --object-format="$FORMAT" origin.git
git init -q --initial-branch=main --object-format="$FORMAT" seed; cd seed
echo one > README.md; echo old > old.txt; mkdir -p src .github/workflows; echo 'on: old' > .github/workflows/ci.yml
for n in 1 2 3 4 5 6 7 8 9; do echo "$n" > "src/$n"; done
git add .; git commit -qm Start; echo two > README.md; git commit -qam Second; git push -q "$ORIGIN" main
`, "ORIGIN="+origin, "FORMAT="+format); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	served = gittest.NewForge(t, origin)
	if output, err := gittest.Shell(t, root, setup, append(served.Environment, "ORIGIN="+origin, "URL="+gittest.ForgeURL)...); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	control = t.TempDir()
	for _, entry := range served.Environment {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
	for name, value := range map[string]string{
		"TSUNE_DIR": control, "TSUNE_JOB_ID": "j_1", "TSUNE_REPO": gittest.ForgeRepository, "TSUNE_STARTED_BY": "", contract.BranchEnv: "tsune/j_1",
		"GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test", contract.BaseSHAEnv: "", contract.BaseBranchEnv: "main",
		contract.BaseRefEnv: contract.BaseRef("main"), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(filepath.Join(root, "work"))
	served.Contacts()
	return control, origin, served
}

func requirePushed(t *testing.T, origin string, served *gittest.Forge, contacts int) {
	t.Helper()
	head := runGitCLI(t, ".", "rev-parse", "HEAD")
	served.Contacts()
	code, stdout, stderr := push(t)
	if asked := served.Contacts(); len(asked) > contacts {
		t.Errorf("git asked the forge for %q, want at most %d calls", asked, contacts)
	}
	if code != 0 || pushedBranch(t, origin) != head {
		t.Fatalf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, origin), head)
	}
}

func TestAnHonestChangeIsPushedWhateverItsObjectsAre(t *testing.T) {
	const (
		clone  = `git clone -q "$URL" work; cd work` + jobBranch
		commit = "\ngit add -A; git commit -qm Work\n"
		person = `
git clone -q "$ORIGIN" ../person; cd ../person; echo base > .github/workflows/ci.yml; for n in 1 2 3; do echo "base $n" > "src/$n"; done
git commit -qam Person; git push -q origin main; cd ../work
`
		merge   = "git fetch -q; git merge -q --no-edit refs/remotes/origin/main\n"
		onBase  = `git clone -q "$ORIGIN" first; cd first; `
		offBase = "\ngit push -q origin main; cd ..\n"
		module  = `git update-index --add --cacheinfo "160000,$(printf '%040d' $n),lib"; git commit -qm Work; `
	)
	inBothFormats := []string{"an empty commit", "a moved folder", "merges of newer bases", "a clone with no files"}
	thenHeld := []string{"merges of newer bases", "packs with every index", "a clone with no files"}
	for _, test := range []struct {
		name, setup string
		contacts    int
	}{
		{"an empty commit", clone + `git commit -q --allow-empty -m Nothing`, 2},
		{"a repository with one commit", `git -C "$ORIGIN" update-ref refs/heads/main main~1` + "\n" + clone + `echo new > new.txt` + commit, 2},
		{"more work on a branch that the forge has", clone + `echo new > new.txt` + commit + `git push -q origin tsune/j_1; echo more > more.txt` + commit, 2},
		{"each kind of change to a file", clone + `
echo new > new.txt; : > empty.txt; git mv old.txt moved.txt; git rm -q src/1 src/2 src/3; mkdir src/2; echo x > src/2/x; ln -s ../README.md src/3
chmod +x src/4; head -c 300000 /dev/urandom > picture.png` + commit, 2},
		{"a moved folder", clone + `git mv src lib` + commit, 2},
		{"a submodule that is new, then changes, then becomes a file", clone + `for n in 7 8; do ` + module + `done; git rm -q --cached lib; rm -rf lib; echo x > lib` + commit, 2},
		{"settings of git that the change leaves alone", onBase + `
echo '* text=auto' > .gitattributes; echo '* text=auto' > src/.gitattributes; printf '[submodule "m"]\n\tpath = m\n\turl = ./m\n' > .gitmodules` + commit + offBase + clone + `echo new > new.txt; echo new > src/new.txt` + commit, 2},
		{"a long line in the settings of git", clone + `printf '*.x %03000d\n' 7 > .gitattributes` + commit, 2},
		{"folders whose modes start with a zero", onBase + `
tree=$(git ls-tree HEAD | while read -r mode kind id name; do [ "$kind" = blob ] || mode=040000; printf '%s %s\0' "$mode" "$name"; echo "$id" | xxd -r -p; done | git hash-object -t tree -w --stdin --literally)
git update-ref HEAD "$(git commit-tree -p HEAD -m Modes "$tree")"` + offBase + clone + `echo new > new.txt` + commit, 2},
		{"a rebase onto a newer base", clone + `echo new > new.txt` + commit + person + `git fetch -q; git rebase -q refs/remotes/origin/main`, 2},
		{"merges of newer bases", clone + `echo new > src/9` + commit + person + merge + `cd ../person; echo later > src/4; git commit -qam Later; git push -q origin main; cd ../work; ` + merge, 2},
		{"a newer base that the work does not have", clone + `echo new > new.txt` + commit + person, 2},
		{"a merge of other work", clone + `git switch -qc side; echo side > side.txt` + commit + `git switch -q tsune/j_1; echo new > new.txt` + commit + `git merge -q --no-edit side`, 2},
		{"a merge of some branches", clone + `for n in a b c; do git switch -qc $n refs/remotes/origin/main; echo $n > $n.txt; git add .; git commit -qm $n; done; git switch -q tsune/j_1; git merge -q --no-edit a b c`, 2},
		{"a merge of work with no common start", clone + `git switch -q --orphan apart; echo apart > apart.txt; echo gone > gone.txt` + commit + `git rm -q gone.txt; git commit -qm Remove; git switch -q tsune/j_1; git merge -q --no-edit --allow-unrelated-histories apart`, 2},
		{"an undone commit", clone + `echo new > new.txt` + commit + `git revert --no-edit HEAD`, 2},
		{"packs with every index", clone + `echo new > new.txt` + commit + `git repack -adbq; git commit-graph write --reachable; git multi-pack-index write --bitmap`, 2},
		{"packs and the files of the same objects", clone + `echo new > new.txt` + commit + `git repack -aq`, 2},
		{"objects of another clone", `git clone -q "$ORIGIN" shared; git clone -q --reference shared "$URL" work; cd work` + jobBranch + `echo new > new.txt` + commit, 2},
		{"a linked worktree", `git clone -q "$URL" shared; git -C shared worktree add -q --detach ../work; cd work` + jobBranch + `echo new > new.txt` + commit, 2},
		{"refs in a table", `git clone -q --ref-format=reftable "$URL" work; cd work` + jobBranch + `echo new > new.txt` + commit, 2},
		{"a clone with no files", `git clone -q --filter=blob:none "$URL" work; cd work` + jobBranch + person + `git fetch -q; for n in 1 2 3 4 5 6 7 8 9; do echo "new $n" > "src/$n"; done` + commit + `git merge -q -X ours --no-edit refs/remotes/origin/main`, 4},
		{"a clone with no files, on a base it did not read", `git clone -q --filter=blob:none --sparse "$URL" work; cd work` + jobBranch + `git rm -rq --sparse src; git commit -qm Work`, 4},
		{"a clone with no folders", `git clone -q --filter=tree:0 "$URL" work; cd work` + jobBranch + `echo new > src/1` + commit + person, 6},
	} {
		for _, format := range []string{"sha1", "sha256"} {
			if format == "sha256" && !slices.Contains(inBothFormats, test.name) {
				continue
			}
			t.Run(test.name+", "+format, func(t *testing.T) {
				_, origin, served := servedPush(t, format, test.setup)
				requirePushed(t, origin, served, test.contacts)
				if format == "sha1" && slices.Contains(thenHeld, test.name) {
					requireProtectedChangeHeld(t, origin)
				}
			})
		}
	}
}

func requireProtectedChangeHeld(t *testing.T, origin string) {
	t.Helper()
	commitFile(t, ".", ".github/workflows/ci.yml", "on: changed\n")
	before := forgeRefs(t, origin)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, origin, before, code, stdout, stderr)
	if !strings.Contains(stderr, protectedChange) {
		t.Errorf("stderr = %s, want %q", stderr, protectedChange)
	}
}

func TestAProtectedPathInADamagedFolderIsNotPushed(t *testing.T) {
	const folders = `
entry() { printf '%s %s\0' "$1" "$2"; echo "$3" | xxd -r -p; }
folder() { git hash-object -t tree -w --stdin --literally; }
work() { git update-ref refs/heads/tsune/j_1 "$(git commit-tree -p main -m Work "$1")"; }
old=$(git rev-parse main:.github); file=$(git rev-parse main:work.txt)
new=$(entry 40000 workflows "$(entry 100644 ci.yml "$file" | folder)" | folder)
`
	for _, test := range []struct{ name, script string }{
		{"entries out of order", `work "$( { entry 100644 work.txt "$file"; entry 40000 .github "$new"; } | folder)"`},
		{"the same name twice", `work "$( { entry 40000 .github "$old"; entry 40000 .github "$new"; entry 100644 work.txt "$file"; } | folder)"`},
		{"an empty name", `work "$( { entry 40000 "" "$(entry 40000 .github "$new" | folder)"; entry 40000 .github "$old"; entry 100644 work.txt "$file"; } | folder)"`},
		{"a name with a slash", `work "$( { entry 40000 .github "$old"; entry 100644 .github/workflows/ci.yml "$file"; entry 100644 work.txt "$file"; } | folder)"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, remote := pushStep(t)
			baseHas(t, remote, "work.txt", "base\n")
			baseHas(t, remote, ".github/workflows/old.yml", "on: old\n")
			shell(t, folders+test.script)
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if said := lastLine(stderr); !strings.Contains(said, protectedChange) && !strings.Contains(said, "pushed nothing") {
				t.Errorf("the last line is %q, want that nothing was pushed or %q", said, protectedChange)
			}
		})
	}
}

func TestARefusalNamesThePatchOnlyWhenThereIsOne(t *testing.T) {
	control, remote := pushStep(t)
	before := forgeRefs(t, remote)
	shell(t, `id=$(git rev-parse HEAD:work.txt); rm -f ".git/objects/$(echo "$id" | cut -c 1-2)/$(echo "$id" | cut -c 3-)"; ! git cat-file -e "$id"`)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	_, err := os.Stat(filepath.Join(control, contract.PatchFile))
	if said := lastLine(stderr); !strings.Contains(said, "pushed nothing") || (err == nil) != strings.Contains(said, contract.PatchFile) || err != nil && strings.Contains(said, "apply the patch") {
		t.Errorf("the last line is %q and the patch gives %v", said, err)
	}
}

func TestAPushLeavesNoFolderBehind(t *testing.T) {
	for name, script := range map[string]string{
		"pushed":      `:`,
		"held":        `mkdir -p .github; echo x > .github/ci.yml; git add .; git commit -qm Later`,
		"not checked": `id=$(git rev-parse HEAD:work.txt); rm -f ".git/objects/$(echo "$id" | cut -c 1-2)/$(echo "$id" | cut -c 3-)"`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _ = pushStep(t)
			shell(t, script)
			temporary := t.TempDir()
			t.Setenv("TMPDIR", temporary)
			if code, stdout, stderr := push(t); (code == 0) != (name == "pushed") {
				t.Fatalf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			if left, err := os.ReadDir(temporary); err != nil || len(left) != 0 {
				t.Errorf("left = %v, err = %v", left, err)
			}
		})
	}
}
