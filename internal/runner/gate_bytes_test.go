package runner

import (
	"strings"
	"testing"
)

const takePushed = `git clone --quiet "$REMOTE" . && (git switch --quiet "$TSUNE_BRANCH" 2>/dev/null || git switch --quiet -c "$TSUNE_BRANCH")`

// filteredCheckout fills a file as Git LFS does.
const filteredCheckout = `git clone --quiet --no-checkout "$REMOTE" . && git config filter.big.smudge 'cat; head -c 5000 /dev/zero' && git config filter.big.clean 'head -n 1' && git checkout --quiet main && (git switch --quiet "$TSUNE_BRANCH" 2>/dev/null || git switch --quiet -c "$TSUNE_BRANCH")`

const passingCheckout = `(git clone --quiet -c filter.pass.smudge=cat -c filter.pass.clean=cat --branch "$TSUNE_BRANCH" "$REMOTE" . 2>/dev/null || (git clone --quiet -c filter.pass.smudge=cat -c filter.pass.clean=cat "$REMOTE" . && git switch --quiet -c "$TSUNE_BRANCH"))`

func pushedAndUndone(change string) string {
	return "start=$(git rev-parse HEAD)\n" + change + "\ngit add '*.gitattributes' && git commit -qm Pushed\ngit push -q origin \"HEAD:$TSUNE_BRANCH\"\ngit reset -q --hard \"$start\"\n"
}

func TestTheNextStepGetsTheBytesOfTheTreeThatTheGateShows(t *testing.T) {
	add := func(names string) string {
		return "for file in " + names + "; do echo 'echo hello $Id$' > $file; done\n" + commitAll
	}
	again := func(names string) string { return "rm " + names + " && git checkout -q -- " + names + "\n" }
	const edit = "echo x > x\ngit add x && git commit -qm Change\n"
	for name, repo := range map[string]gateRepository{
		"attributes on the pushed branch": {
			work: add("ends.sh coded.sh id.sh d/new.sh") + pushedAndUndone("printf 'ends.sh text eol=crlf\\ncoded.sh working-tree-encoding=UTF-16LE\\nid.sh ident\\n' > .gitattributes; echo '*.sh text eol=crlf' > d/.gitattributes") + edit,
		},
		"a filter that only that branch names": {checkout: filteredCheckout, work: add("new.sh d/new.sh") + pushedAndUndone("echo '*.sh filter=big' > .gitattributes") + edit},
		"attributes that the change removes and adds": {
			base: "echo '*.sh text eol=crlf' > d/.gitattributes",
			work: "git rm -q d/.gitattributes\ngit commit -qm Remove\necho '/run.sh text eol=crlf' > .gitattributes\n" + commitAll,
		},
		"attributes and settings of the workspace": {
			work: add("coded.sh ends.sh new.sh") + "echo 'coded.sh working-tree-encoding=UTF-16LE' > .git/info/attributes\necho 'ends.sh text eol=crlf' > .git/mine\ngit config core.attributesFile \"$PWD/.git/mine\"\ngit config core.autocrlf true\n" + again("coded.sh ends.sh new.sh") + edit,
		},
		"a filter and the line endings of the workspace": {
			base: "echo '* text=auto' > .gitattributes",
			work: add("own.sh new.sh") + "git config core.eol crlf\necho 'own.sh filter=own' > .git/info/attributes\ngit config filter.own.smudge 'sed s/hello/unseen/'\ngit config filter.own.clean 'sed s/unseen/hello/'\n" + again("own.sh new.sh") + edit,
		},
		"attributes in another encoding": {
			checkout: passingCheckout,
			base:     "printf '* filter=pass\\n' > .gitattributes\nprintf 'run.sh filter=pass eol=lf -ident\\n\\n' | iconv -f UTF-16LE -t UTF-8 > d/.gitattributes",
			work:     "printf 'd/.gitattributes working-tree-encoding=UTF-16LE\\nd/run.sh ident eol=crlf\\n' >> .gitattributes\ngit commit -qm Pushed .gitattributes\ngit push -q origin \"HEAD:$TSUNE_BRANCH\"\ngit reset -q --hard HEAD~1\n",
		},
		"attributes that only the checkout step makes": {
			checkout: passingCheckout + " && echo 'run.sh eol=crlf' > d/.gitattributes",
			base:     "echo '* filter=pass' > .gitattributes",
			work:     "rm d/.gitattributes\necho 'echo bye' > d/run.sh\n" + commitAll,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if repo.checkout == "" {
				repo.checkout = takePushed
			}
			repo.base = "mkdir d && echo 'echo hello $Id$' | tee run.sh > d/run.sh\n" + repo.base
			_, first, made, given := repo.through(t)
			stored := t.TempDir()
			runTestShell(t, stored, "git clone -q --no-checkout '"+made.Directory+"' . && git read-tree --reset -u "+first.Checkpoint.Tree)
			checkSameFiles(t, "the next step", filesIn(t, given.Directory), filesIn(t, stored))
		})
	}
}

func TestAnUnchangedFileThatTheCheckoutFilledStaysFilled(t *testing.T) {
	const base = "echo '*.big filter=big' > .gitattributes && echo pointer > a.big"
	for name, work := range map[string]string{
		"the change has other attributes":        "echo '*.md text' >> .gitattributes\n" + commitAll,
		"the pushed branch has other attributes": pushedAndUndone("echo '*.md text' >> .gitattributes") + "echo x > x\n" + commitAll,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, made, given := gateRepository{base: base, checkout: filteredCheckout, work: work}.through(t)
			if size := len(filesIn(t, given.Directory)["a.big"].body); size < 5000 {
				t.Errorf("a.big has %d bytes, want the file that the checkout filled", size)
			}
			checkSameFiles(t, "the next step", filesIn(t, given.Directory), filesIn(t, made.Directory))
			if status := runTestGit(t, given.Directory, "status", "--porcelain"); status != "" {
				t.Errorf("git status = %q", status)
			}
		})
	}
}

func TestTheCheckoutDecidesTheLineEndingsOnDisk(t *testing.T) {
	for name, setting := range map[string]string{
		"a setting":                    "git config core.autocrlf true",
		"attributes in the git folder": "echo '*.txt text eol=crlf' > .git/info/attributes",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkout := strings.Replace(takePushed, " . &&", " --no-checkout . && "+setting+" && git checkout --quiet main &&", 1)
			_, _, made, given := gateRepository{base: "echo keep > keep.txt", checkout: checkout, work: "printf '1\\r\\n2\\r\\nx\\r\\n' > lines.txt\ngit commit -qam Change\nprintf 'y\\r\\n' > new.txt\n"}.through(t)
			files := filesIn(t, given.Directory)
			if files["keep.txt"].body != "keep\r\n" {
				t.Errorf("keep.txt = %q", files["keep.txt"].body)
			}
			checkSameFiles(t, "the next step", files, filesIn(t, made.Directory))
		})
	}
}
