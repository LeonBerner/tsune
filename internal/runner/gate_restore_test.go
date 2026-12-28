package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

type gateRepository struct{ init, base, checkout, work string }

func seedRemote(t *testing.T, init, base string) string {
	t.Helper()
	return filepath.Join(gittest.CopyOf(t, init+"\n"+base, func(root string) {
		bare, seed := filepath.Join(root, "remote.git"), filepath.Join(root, "seed")
		runTestShell(t, root, "git init --quiet --bare --initial-branch=main "+init+" remote.git && git init --quiet --initial-branch=main "+init+" seed")
		runTestShell(t, bare, "git config uploadpack.allowFilter true\ngit config uploadpack.allowAnySHA1InWant true")
		runTestShell(t, seed, "git remote add origin '"+bare+"'\necho hello > README.md\nprintf '1\\n2\\n3\\n' > lines.txt\n"+base+"\ngit add -A && { git diff --cached --quiet || git commit --quiet -m Start; } && git push --quiet origin main")
	}), "remote.git")
}

func (r gateRepository) steps(bare, work string) []runnerv1.Step {
	checkout := r.checkout
	if checkout == "" {
		checkout = checkoutScript(bare)
	}
	return []runnerv1.Step{
		{Name: "checkout", Run: strings.ReplaceAll(checkout, "$REMOTE", "file://"+bare)},
		{Name: "work", Run: "set -e\n" + work},
		{Name: "approve", Gate: &runnerv1.Gate{Message: "Go on?"}},
		{Name: "next", Run: "true"},
	}
}

func resumeAt(steps []runnerv1.Step, checkpoint *runnerv1.Checkpoint) runnerv1.RunRequest {
	request := stepsRequest(steps...)
	request.ResumeFromStep, request.Checkpoint = "next", checkpoint
	return request
}

const commitAll = "git add -A && git commit --quiet -m Change\n"

func (r gateRepository) through(t *testing.T) (bare string, first runnerv1.Completion, made, given Workspace) {
	t.Helper()
	bare = seedRemote(t, r.init, r.base)
	first, made = runWithForge(t, stepsRequest(r.steps(bare, r.work)...), bare)
	if first.State != StateWaiting {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	second, given := runWithForge(t, resumeAt(r.steps(bare, "exit 99"), first.Checkpoint), bare)
	if second.State != StateSucceeded {
		t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
	}
	return bare, first, made, given
}

// saved is the change that a gate after the work would save. No run starts.
func (r gateRepository) saved(t *testing.T, bare, branch string) *runnerv1.Checkpoint {
	t.Helper()
	workspace := prepare(t, stepsRequest())
	runTestShell(t, workspace.Directory, "TSUNE_BRANCH=tsune/j_1\n"+r.steps(bare, "")[0].Run)
	base, err := noteBase(workspace, branch, "")
	if err != nil {
		t.Fatal(err)
	}
	runTestShell(t, workspace.Directory, r.work)
	checkpoint, err := saveCheckpoint(workspace, base, "next")
	if err != nil {
		t.Fatal(err)
	}
	return checkpoint
}

func message(text string) string {
	return "echo line >> README.md\ngit commit --quiet --all --cleanup=verbatim -m " + quoted(text) + "\n"
}

func TestAnHonestJobGoesOnAfterItsGate(t *testing.T) {
	const partial = `git clone --quiet --filter=blob:none "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`
	const shallow = `git clone --quiet --depth=1 "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`
	const filled = `git clone --quiet --no-checkout "$REMOTE" . && git config filter.big.smudge 'cat; head -c 5000000 /dev/zero' && git config filter.big.clean 'head -n 1' && git checkout --quiet main && git switch --quiet -c "$TSUNE_BRANCH"`
	for name, repo := range map[string]gateRepository{
		"every kind of file": {
			base: `seq 1 30 > numbers && seq 1 50 > a && seq 100 150 > b && seq 1 9 > plain && cp plain folder && cp plain mode && echo '*.log' > .gitignore
printf 'one\r\ntwo\r\nthree\r\n' | tee dos.txt | tee lf.txt > open.txt
mkdir docs d e f && printf 'a guide\nwith lines\nto keep\n' > docs/guide.md && echo 1 > d/a && echo 2 > d/b && echo 1 > e/a && echo 1 > f/a && ln -s e l
head -c 3000 /dev/urandom > blob`,
			work: `git config diff.renames copies
git mv docs/guide.md docs/new.md
git mv numbers moved && sed 's/^2$/two/' moved > t && mv t moved
cp a copy && echo eleven >> copy && echo end >> a
ln -s docs/new.md link
printf '\000\001' > a.bin && head -c 3000 /dev/urandom >> blob
: > empty
mkdir 'é b' 'b b' 'x b' && echo c > 'é b/x.txt' && echo a > 'a "q".txt' && echo b > 'tab	here.txt' && printf d > 'new
line.txt' && echo 1 > 'b b/x y' && echo 2 > ' lead' && echo 3 > 'trail ' && echo 4 > 'a b\c' && echo 5 > '-dash' && echo 6 > 'ü' && : > 'e b' && : > 'x b/x'
printf a > none && printf one > lines.txt
printf 'a  \n\n\n' > spaces && printf -- '-- a\n---\n` + strings.TrimSpace(mailStart) + `\n' > mail
printf 'one\r\n2\r\nthree\r\n' > dos.txt && printf 'one\ntwo\nthree\n' > lf.txt && printf 'a\r\nb\r\n' > new.dos && printf 'a\r\nb\n' > mixed
(seq 1 4000; printf 'a\000b\n') > late
echo l > a.log
` + commitAll + `git revert --no-edit HEAD && git revert --no-edit HEAD
rm plain && ln -s dos.txt plain
rm folder && mkdir folder && echo x > folder/x
rm -r d f && echo d > d && ln -s e/a f
rm l && mkdir l && echo 1 > l/a
mv a t && mv b a && mv t b
chmod +x mode
rm blob
` + commitAll + `rm -r l && ln -s README.md l
rm README.md && mkdir README.md && echo y > README.md/y
` + commitAll + `cp moved copied && echo eleven >> copied && echo end >> moved
echo a > 'b "q".txt' && echo b > 'more	tabs.txt' && printf d > 'one
more.txt'
printf 'one\r\n2\r\nthree\r\n' > open.txt && printf 'y\r\n' > open.dos
echo end >> late && printf '\000\002' > b.bin
chmod +x lines.txt
echo i > i && git add -N i
`,
		},
		"every kind of commit": {
			work: message("Edit\n\nSee:\n\n"+otherFile) +
				"sed 's/^2$/two/' lines.txt > t && mv t lines.txt\n" + message("Edit\n\nSee:\n\n"+otherLine) +
				message("Edit\n\nIndex: other.txt\n--- /dev/null\n+++ b/other.txt\n@@ -0,0 +1 @@\n+other\n") +
				message("Edit\n\nNotes\n---\n"+otherFile) + message("Edit\n\n"+mailStart+otherMail) +
				message("Edit\n\nabove\n-- >8 --\nbelow\n") + message("Edit\n\nFrom here on it is different.\n") +
				message("Edit\n\nFrom: Owner <owner@example.test>\nSubject: Another subject\n\nCo-Authored-By: a <a@example.test>\n") +
				message("[config] Edit\n\nBody\n") + message("Edit\nthe lines\n\nBody\n---\nMore\n") +
				`git commit --quiet --allow-empty -m Empty && git commit --quiet --allow-empty -m Again
echo x > x && git add x && git commit --quiet --allow-empty-message -m ''
echo y > x && printf 'Gr\374n\n\nB\344r\n' > "$TSUNE_DIR/m" && git -c i18n.commitEncoding=ISO-8859-1 commit --quiet --all -F "$TSUNE_DIR/m"
echo z > x && git add x
printf 'tree %s\nparent %s\nauthor a <a@b> 1 +0000\ncommitter a <a@b> 1 +0000\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n abc=\n -----END PGP SIGNATURE-----\n\nSigned\n' $(git write-tree) $(git rev-parse HEAD) > "$TSUNE_DIR/c"
git reset -q --hard $(git hash-object -t commit -w "$TSUNE_DIR/c")
echo x > uncommitted
`,
		},
		"every kind of merge": {
			base: twoCommitsOnMain,
			work: "git reset -q --hard origin/main~1\necho x > x\n" + commitAll + "git merge -q -s ours -m Ours origin/main\n" +
				"git switch -q -c old origin/main~1\necho o > o.txt\n" + commitAll + "git switch -q -\ngit merge -q --no-ff --no-commit old\necho edit >> lines.txt\ngit commit -qam Edited\n" +
				"for b in one two three four; do git switch -q -c $b origin/main; echo $b > $b.txt; git add .; git commit -qm $b; done\ngit switch -q \"$TSUNE_BRANCH\"\n" +
				"git merge -q -m Octopus one two\ngit merge -q -s ours -m Octopus three four\n" +
				onNewerMain("echo n > n.txt") + pullMain + "echo y > y.txt\n",
		},
		"a merge whose first parent is an older main": {
			base: twoCommitsOnMain,
			work: "git reset -q --hard $(git commit-tree 'origin/main~1^{tree}' -p origin/main~1 -p origin/main -m Merge)\n",
		},
		"SHA-256": {
			init: "--object-format=sha256",
			work: "git switch -q -c side\necho s > side.txt\n" + commitAll + "git switch -q -\necho m >> lines.txt\n" + commitAll + "git merge -q --no-ff -m Merge side\necho b > new.txt\n",
		},
		"settings that change a diff": {
			work: `git config diff.noprefix true && git config format.noprefix true && git config diff.srcPrefix q/ && git config diff.mnemonicPrefix true
git config color.ui always && git config diff.context 0 && git config status.showUntrackedFiles no && git config core.quotePath false
git config format.headers 'Content-Transfer-Encoding: base64' && git config i18n.logOutputEncoding UTF-16
mkdir x && echo a > x/new.txt && sed 's/^2$/two/' lines.txt > t && mv t lines.txt
` + commitAll + "echo b > x/later.txt\ngit config diff.orderFile /nope\n",
		},
		"attributes outside the repository": {work: "echo '* -diff' > .git/info/attributes\necho a > a.txt\n" + commitAll + "echo b > b.txt\n"},
		"attributes in the repository": {
			base: "printf '* text=auto\\n*.bat eol=crlf\\n*.raw -diff\\n*.lock binary\\n' > .gitattributes\nprintf 'a\\r\\nb\\r\\n' > run.bat\nprintf 'a\\nb\\n' > data.raw\necho 1 > x.lock\n",
			work: "printf 'a\\r\\nc\\r\\n' > run.bat\nprintf 'a\\nc\\n' > data.raw\necho 2 > x.lock\n" + commitAll + "printf 'd\\r\\n' >> run.bat\necho e >> data.raw\n",
		},
		"nothing at all":       {work: ":\n"},
		"a history of its own": {work: "git switch -q --orphan pages\necho page > index.html\n" + commitAll + "echo more >> index.html\n" + commitAll},
		"a partial clone":      {base: "seq 1 9 > gone.txt && git add -A && git commit -qm More && rm gone.txt", checkout: partial, work: "git rm -q lines.txt\n" + commitAll + "echo x >> README.md\n"},
		"a shallow clone":      {base: "git add -A && git commit -qm More && echo x > x.txt", checkout: shallow, work: "echo y > y.txt\n" + commitAll + "echo z > z.txt\n"},
		"a shallow clone of a pushed branch": {
			base:     "git add . && git commit -qm First && git switch -q -c work && echo 1 > one && git add . && git commit -qm One && echo 2 > two && git add . && git commit -qm Two && git push -q origin work && git switch -q main && echo n > n",
			checkout: `git clone --quiet --depth=1 "$REMOTE" . && git fetch --quiet --depth=1 origin work:work && git switch --quiet work`,
			work:     "echo y > y.txt\n" + commitAll,
		},
		"an older main in a shallow clone": {
			checkout: `git clone --quiet --depth=3 "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`,
			base:     longMerge,
			work:     "git reset -q --hard origin/main~2\n",
		},
		"a sparse checkout": {
			base:     "mkdir in out && echo 1 > in/a && echo 1 > out/a",
			checkout: `git clone --quiet --sparse "$REMOTE" . && git sparse-checkout set in && git switch --quiet -c "$TSUNE_BRANCH"`,
			work:     "echo 2 > in/a\n" + commitAll + "echo 3 > in/b\n",
		},
		"a filter that makes files large": {
			base:     "echo '*.big filter=big' > .gitattributes && echo pointer > a.big && echo pointer > b.big",
			checkout: filled,
			work:     "echo x > x\n" + commitAll + "echo y > y\n",
		},
		"a filter and a job that commits nothing": {
			base:     "echo '*.big filter=big' > .gitattributes && echo pointer > ' a.big' && echo pointer > b.big",
			checkout: filled,
			work:     "echo y > y\n",
		},
		"files that the checkout makes": {
			checkout: `git clone --quiet "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH" && echo made > made.txt && echo more >> README.md`,
			work:     "echo x > x\ngit add x && git commit -qm X\necho again >> made.txt\n",
		},
		"a checkout of the pushed branch": {
			checkout: takePushed,
			work:     "echo x > x\n" + commitAll + "git push -q origin HEAD\necho y > y\n" + commitAll + "echo z > z\n",
		},
		"conflicts that stay open": {
			work: "git switch -q -c side\necho side > README.md\n" + commitAll + "git switch -q -\necho main > README.md\n" + commitAll + "git merge -q side || true\n",
		},
		"a repository without a commit": {
			checkout: `git init --quiet . && git switch --quiet -c "$TSUNE_BRANCH"`,
			work:     "echo x > x\n" + commitAll + "echo y > y\n" + commitAll + "echo z > z\n",
		},
		"a checkout with a submodule": {
			base:     "git init -q lib && (cd lib && echo l > l && git add l && git commit -qm L && git remote add origin ./lib)\ngit config -f .gitmodules submodule.lib.path lib && git config -f .gitmodules submodule.lib.url ./lib",
			checkout: `git clone --quiet "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"`,
			work:     "echo x > x\n" + "git add x && git commit -qm X\necho y > y\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare, first, made, given := repo.through(t)
			got, want := filesIn(t, given.Directory), filesIn(t, made.Directory)
			delete(want, "a.log")
			checkSameFiles(t, "the next step", got, want)
			if name != "a history of its own" {
				if got, want := runTestGit(t, given.Directory, "branch", "--show-current"), runTestGit(t, made.Directory, "branch", "--show-current"); got != want {
					t.Errorf("the next step is on the branch %q, want %q", got, want)
				}
			}
			if got := runTestGit(t, given.Directory, "rev-parse", "HEAD"); got != first.Checkpoint.HeadSHA || got != runTestGit(t, made.Directory, "rev-parse", "HEAD") {
				t.Errorf("the next step starts at %s, and the gate shows %s", got, first.Checkpoint.HeadSHA)
			}
			runTestGit(t, given.Directory, "fsck", "--connectivity-only")
			// A sparse checkout has no file outside its folders on disk.
			if name != "a sparse checkout" {
				checkEachParent(t, bare, given.Directory, first.Checkpoint)
			}
		})
	}
}

func TestAChangedSubmoduleIsPartOfTheChange(t *testing.T) {
	module := seedRemote(t, "", "")
	old := runTestGit(t, module, "rev-parse", "main")
	bare := seedRemote(t, "", "git -c protocol.file.allow=always submodule --quiet add 'file://"+module+"' lib")
	runTestShell(t, t.TempDir(), "git clone -q '"+module+"' . && echo n > n && git add n && git commit -qm n && git push -q origin main")
	want := runTestGit(t, module, "rev-parse", "main")
	repo := gateRepository{}
	first, _ := run(t, stepsRequest(repo.steps(bare, "git update-index --cacheinfo 160000,"+want+",lib\ngit commit -qm Move\n")...))
	if first.State != StateWaiting {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	change := contract.ReadCheckpoint(first.Checkpoint)
	if len(change.Commits) != 1 || len(change.Commits[0].Files) != 1 || strings.Join(change.Commits[0].Files[0].Hunks[0].Lines, "\n") != "-Subproject commit "+old+"\n+Subproject commit "+want {
		t.Fatalf("the gate shows %+v, want the commit of the submodule", change.Commits)
	}
	second, given := run(t, resumeAt(repo.steps(bare, "exit 99"), first.Checkpoint))
	if second.State != StateSucceeded {
		t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
	}
	if got := runTestGit(t, given.Directory, "rev-parse", "HEAD:lib"); got != want {
		t.Fatalf("the submodule is at %s, want %s", got, want)
	}
}

func TestANestedRepositoryIsNeitherShownNorPassedOn(t *testing.T) {
	bare := seedRemote(t, "", "")
	repo := gateRepository{}
	first, _ := run(t, stepsRequest(repo.steps(bare, "echo x > x\ngit clone -q '"+bare+"' nested\n")...))
	if first.State != StateWaiting {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	if files := contract.ReadCheckpoint(first.Checkpoint).Uncommitted; len(files) != 1 || files[0].Path != "x" {
		t.Fatalf("the gate shows %+v, want only x", files)
	}
	second, given := run(t, resumeAt(repo.steps(bare, "exit 99"), first.Checkpoint))
	if second.State != StateSucceeded {
		t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
	}
	if _, err := os.Stat(filepath.Join(given.Directory, "nested")); !os.IsNotExist(err) {
		t.Fatalf("nested is in the workspace of the next step: %v", err)
	}
}

func TestAGateRefusesAChangeThatItCannotShow(t *testing.T) {
	for name, test := range map[string]struct{ work, want string }{
		"a repository that is gone":     {"echo x > x\n" + commitAll + "git push -q origin HEAD\nrm -rf .git\n", "no git repository any more"},
		"a hidden start of the history": {"echo e > e\n" + commitAll + "echo f > f\n" + commitAll + "git rev-parse HEAD > .git/shallow\n", "not on the base branch"},
		"a commit that git replaces":    {"echo e > e\n" + commitAll + "git replace --graft HEAD\n", ""},
		"a base with another history":   {"echo e > e\n" + commitAll + "git replace origin/main HEAD\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare := seedRemote(t, "", "")
			first, _ := run(t, stepsRequest(gateRepository{}.steps(bare, test.work)...))
			if test.want != "" {
				if first.State != StateFailed || first.FailedStep != "approve" || !strings.Contains(first.Error, test.want) {
					t.Fatalf("the run to the gate = %s %q, want %q", first.State, first.Error, test.want)
				}
				return
			}
			if first.State != StateWaiting {
				t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
			}
			change := contract.ReadCheckpoint(first.Checkpoint)
			files := change.Uncommitted
			if len(change.Commits) == 1 {
				files = change.Commits[0].Files
			}
			if len(files) != 1 || files[0].Path != "e" {
				t.Fatalf("the gate shows %+v, want e", change)
			}
			if second, _ := run(t, resumeAt(gateRepository{}.steps(bare, "exit 99"), first.Checkpoint)); second.State != StateSucceeded {
				t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
			}
		})
	}
}

func TestASecretThatAPersonAllowedStopsNoLaterGate(t *testing.T) {
	bare := seedRemote(t, "", "")
	repo := gateRepository{}
	secret := "echo " + leakedToken + " > fixture.txt\n" + commitAll + "git push -q origin HEAD\n"
	pushed := stepsRequest(repo.steps(bare, secret)...)
	if result, _ := run(t, pushed); result.State != StateFailed || !strings.Contains(result.Error, "fixture.txt:1") {
		t.Fatalf("a gate after a push with a secret = %s %q", result.State, result.Error)
	}
	bare = seedRemote(t, "", "")
	steps := func(work string) []runnerv1.Step {
		return pushSteps(bare, "exit 99", runnerv1.Step{Name: "push", Run: "git push -q origin HEAD"}, approveStep, runnerv1.Step{Name: "next", Run: work}, runnerv1.Step{Name: "again", Gate: &runnerv1.Gate{Message: "Go on?"}}, runnerv1.Step{Name: "last", Run: "true"})
	}
	push := resumeFrom("push", steps("true"), heldWithASecret(t, bare))
	push.PushAllowedBy, push.PushAllowed = "leon", seenFindings
	allowed, _ := run(t, push)
	if allowed.State != StateWaiting {
		t.Fatalf("a gate after an allowed push = %s %q", allowed.State, allowed.Error)
	}
	later := func(work string) runnerv1.Completion {
		result, _ := run(t, resumeAt(steps(work), allowed.Checkpoint))
		return result
	}
	if result := later("echo x > x\n" + commitAll); result.State != StateWaiting {
		t.Fatalf("the next gate = %s %q", result.State, result.Error)
	}
	if result := later("echo " + leakedToken + " > new.txt\n" + commitAll); result.State != StateFailed || !strings.Contains(result.Error, "new.txt:1") {
		t.Fatalf("the next gate with a new secret = %s %q", result.State, result.Error)
	}
}

func TestASecretInACommitMessageStopsTheGate(t *testing.T) {
	bare := seedRemote(t, "", "")
	result, _ := run(t, stepsRequest(gateRepository{}.steps(bare, "echo x > x\ngit add x\ngit commit -qm Add -m '"+leakedToken+"'\n")...))
	if result.State != StateFailed || !strings.Contains(result.Error, "a GitHub token in a commit message") || result.Checkpoint != nil {
		t.Fatalf("the run = %s %q", result.State, result.Error)
	}
}

func TestAGateWithoutACheckoutStepSaysSo(t *testing.T) {
	bare := seedRemote(t, "", "")
	result, _ := run(t, stepsRequest(runnerv1.Step{Name: "clone", Run: checkoutScript(bare)}, runnerv1.Step{Name: "approve", Gate: &runnerv1.Gate{Message: "Go on?"}}, runnerv1.Step{Name: "next", Run: "true"}))
	if result.State != StateFailed || !strings.Contains(result.Error, "no step named checkout") {
		t.Fatalf("the run = %s %q", result.State, result.Error)
	}
}

func TestARestoreRefusesAChangeThatIsNotTheSavedOne(t *testing.T) {
	bare := seedRemote(t, "", "")
	checkout := func(work string) Workspace {
		workspace := prepare(t, stepsRequest())
		runTestShell(t, workspace.Directory, "git clone -q '"+bare+"' . && git switch -q -c tsune/j_1\n"+work)
		return workspace
	}
	saved, err := captureCheckpoint(checkout("sed 's/^2$/two/' lines.txt > t && mv t lines.txt\necho b > b.txt\n"+commitAll+"echo c > c.txt\n"), "", "main", "approve")
	if err != nil {
		t.Fatal(err)
	}
	const otherVersion = "another version of Tsune"
	for name, test := range map[string]struct {
		change func(*runnerv1.Checkpoint)
		want   string
	}{
		"nothing": {func(*runnerv1.Checkpoint) {}, ""},
		"other commits": {func(checkpoint *runnerv1.Checkpoint) {
			checkpoint.Patch = bytes.Replace(checkpoint.Patch, []byte("\n+two\n"), []byte("\n+six\n"), 1)
		}, errOtherChange.Error()},
		"other uncommitted files": {func(checkpoint *runnerv1.Checkpoint) {
			checkpoint.Worktree = bytes.Replace(checkpoint.Worktree, []byte("\n+c\n"), []byte("\n+d\n"), 1)
		}, errOtherChange.Error()},
		"a file that the gate does not show": {func(checkpoint *runnerv1.Checkpoint) {
			before, file, _ := bytes.Cut(checkpoint.Patch, []byte("diff --git a/b.txt b/b.txt\n"))
			_, hunk, _ := bytes.Cut(file, []byte("--- /dev/null\n"))
			checkpoint.Patch = slices.Concat(before, []byte("--- /dev/null\n"), hunk)
			for _, file := range contract.ReadCheckpoint(checkpoint).Commits[0].Files {
				if file.Path == "b.txt" {
					t.Fatal("the gate shows b.txt, and this case needs a form that it does not show")
				}
			}
		}, "b.txt"},
		"an uncommitted file that the gate does not show": {func(checkpoint *runnerv1.Checkpoint) {
			before, file, _ := bytes.Cut(checkpoint.Worktree, []byte("diff --git a/c.txt b/c.txt\n"))
			_, hunk, _ := bytes.Cut(file, []byte("--- /dev/null\n"))
			checkpoint.Worktree = slices.Concat(before, []byte("--- /dev/null\n"), hunk)
			for _, file := range contract.ReadCheckpoint(checkpoint).Uncommitted {
				if file.Path == "c.txt" {
					t.Fatal("the gate shows c.txt, and this case needs a form that it does not show")
				}
			}
		}, "c.txt"},
		"no tree": {func(checkpoint *runnerv1.Checkpoint) { checkpoint.Tree = "" }, otherVersion},
		"a mail": {func(checkpoint *runnerv1.Checkpoint) {
			start, rest, _ := bytes.Cut(checkpoint.Patch, []byte("\n"))
			_, diff, _ := bytes.Cut(rest, []byte("\n\n"))
			checkpoint.Patch = bytes.Join([][]byte{start, []byte("From: a <a@b>\nSubject: [PATCH] Change\n"), diff}, []byte("\n"))
		}, otherVersion},
	} {
		t.Run(name, func(t *testing.T) {
			other := *saved
			test.change(&other)
			err := restoreCheckpoint(t.Context(), checkout(""), &other, "", nil)
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if reflect.DeepEqual(other, *saved) {
				t.Fatal("the test changed nothing in the checkpoint")
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAGateRefusesARepositoryInAFolderOfTheWorkspace(t *testing.T) {
	const push = "echo x > x.txt && git add . && git commit -qm Change && git push -q origin \"HEAD:$TSUNE_BRANCH\")\n"
	for name, test := range map[string]struct{ folder, work string }{
		"a folder":             {"app", "(cd app && " + push},
		"a folder of a folder": {"code/app", "(cd code/app && " + push},
		"a folder that is no repository any more": {"app", "(cd app && " + push + "rm -rf app/.git\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := gateRepository{checkout: `git clone --quiet "$REMOTE" ` + test.folder + ` && cd ` + test.folder + ` && (git switch --quiet "$TSUNE_BRANCH" 2>/dev/null || git switch --quiet -c "$TSUNE_BRANCH")`}
			result, _ := run(t, stepsRequest(repo.steps(seedRemote(t, "", ""), test.work)...))
			if result.State != StateFailed || result.FailedStep != "approve" || result.Checkpoint != nil {
				t.Fatalf("the run = %s %q, want it to stop at the gate", result.State, result.Error)
			}
			if !strings.Contains(result.Error, test.folder) || !strings.Contains(result.Error, "into the workspace itself") {
				t.Errorf("the error = %q, want the folder and the remedy", result.Error)
			}
		})
	}
}

func TestAJobWithoutARepositoryGoesOnAfterItsGate(t *testing.T) {
	for name, checkout := range map[string]string{
		"an empty workspace":  "true",
		"files of the runner": "mkdir -p data && echo 1 > data/one",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := gateRepository{checkout: checkout}
			first, _ := run(t, stepsRequest(repo.steps("", "echo x > x")...))
			if first.State != StateWaiting {
				t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
			}
			if second, _ := run(t, resumeAt(repo.steps("", "exit 99"), first.Checkpoint)); second.State != StateSucceeded {
				t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
			}
		})
	}
}

func TestAGateRefusesARepositoryThatGitCannotRead(t *testing.T) {
	const lost, back = "mv .git/HEAD .git/lost\n", "mv .git/lost .git/HEAD\n"
	for name, test := range map[string]struct{ checkout, work string }{
		"from a later step on": {"", lost},
		"until a later step":   {lost, back},
		"a link to nothing":    {"", "mv .git \"$TSUNE_DIR/lost\"\nln -s lost .git\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare := seedRemote(t, "", "")
			repo := gateRepository{checkout: checkoutScript(bare) + "\n" + test.checkout}
			result, _ := run(t, stepsRequest(repo.steps(bare, "echo e > e\n"+test.work)...))
			if result.State != StateFailed || result.FailedStep != "approve" || result.Checkpoint != nil {
				t.Fatalf("the run = %s %q, want it to stop at the gate", result.State, result.Error)
			}
		})
	}
}

func TestAGateThatShowsNoChangeGivesNoneToTheNextStep(t *testing.T) {
	bare := seedRemote(t, "", "")
	repo := gateRepository{checkout: checkoutScript(bare) + "\nmv .git/HEAD .git/lost\n"}
	steps := repo.steps(bare, "echo e > e\n")
	steps[len(steps)-1].Run = "test -e README.md && test ! -e e"
	first, _ := run(t, stepsRequest(steps...))
	if first.State != StateWaiting {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	if change := contract.ReadCheckpoint(first.Checkpoint); len(change.Commits) != 0 || len(change.Uncommitted) != 0 {
		t.Fatalf("the gate shows %+v, want no change", change)
	}
	if second, _ := run(t, resumeAt(steps, first.Checkpoint)); second.State != StateSucceeded {
		t.Fatalf("the run after the gate = %s %q", second.State, second.Error)
	}
}
