// Package gittest gives a repository settings that name a program, for the tests of each call that
// must start none of them.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Setting is one way in which a repository names a program. Control is a plain git command that
// starts it, so a call that starts nothing is no accident of the setup.
type Setting struct {
	Name, Script, Control string
}

const missingTree = `
for pack in .git/objects/pack/*.pack; do
  [ -f "$pack" ] || continue
  mv "$pack" .git/loose.pack
  rm -f .git/objects/pack/*
  git unpack-objects -q < .git/loose.pack
  rm .git/loose.pack
done
for tree in $(git rev-parse 'HEAD^{tree}' 'origin/main^{tree}'); do
  rm -f ".git/objects/$(echo "$tree" | cut -c1-2)/$(echo "$tree" | cut -c3-)"
done
git config remote.origin.promisor true
`

const allFiles = `mkdir -p .git/info; echo '* filter=named diff=named merge=named' > .git/info/attributes
`

var Settings = []Setting{
	{"missing object, program of the remote", missingTree + `git config remote.origin.uploadpack "$PROGRAM"`, `git status`},
	{"missing object, transport by program", missingTree + `git config remote.origin.url "ext::$PROGRAM %S"; git config protocol.ext.allow always`, `git status`},
	{"missing object, transport by ssh", missingTree + `git config remote.origin.url ssh://host.invalid/x; git config protocol.ssh.allow always; git config core.sshCommand "$PROGRAM"`, `git status`},
	{"missing object, transport by git", missingTree + `git config remote.origin.url git://host.invalid/x; git config protocol.git.allow always; git config core.gitProxy "$PROGRAM"`, `git status`},
	{"transport by program", `git config remote.origin.url "ext::$PROGRAM %S"; git config protocol.ext.allow always`, `git fetch origin`},
	{"transport by program for a rewritten address", `git config "url.ext::$PROGRAM %S .insteadOf" "$(git config remote.origin.url)"; git config protocol.ext.allow always`, `git fetch origin`},
	{"transport by ssh", `git config remote.origin.url ssh://host.invalid/x; git config protocol.ssh.allow always; git config core.sshCommand "$PROGRAM"`, `git fetch origin`},
	{"transport by git", `git config remote.origin.url git://host.invalid/x; git config protocol.git.allow always; git config core.gitProxy "$PROGRAM"`, `git fetch origin`},
	{"program of the remote for a fetch", `git config remote.origin.uploadpack "$PROGRAM"`, `git fetch origin`},
	{"program of the remote for a push", `git config remote.origin.receivepack "$PROGRAM"`, `git push origin HEAD:refs/heads/control`},
	{"hooks of another repository for a push", `git init -q --bare .git/other; cp "$PROGRAM" .git/other/hooks/pre-receive; git config remote.origin.pushurl "$PWD/.git/other"`, `git push origin HEAD:refs/heads/control`},
	{"signed push", `git config push.gpgSign true; git config gpg.program "$PROGRAM"`, `git push origin HEAD:refs/heads/control`},
	{"hooks", `mkdir -p .git/hooks; for hook in applypatch-msg pre-applypatch post-applypatch pre-commit commit-msg post-commit post-checkout post-merge post-rewrite reference-transaction pre-auto-gc post-index-change pre-push pre-rebase; do cp "$PROGRAM" ".git/hooks/$hook"; done`, `git commit --allow-empty -m Control`},
	{"folder of hooks", `mkdir .git/named; for hook in applypatch-msg pre-commit pre-push post-checkout post-index-change reference-transaction; do cp "$PROGRAM" ".git/named/$hook"; done; git config core.hooksPath "$PWD/.git/named"`, `git commit --allow-empty -m Control`},
	{"hooks by a setting", `git config hook.named.command "$PROGRAM"; for event in pre-commit pre-push reference-transaction post-index-change applypatch-msg post-checkout; do git -c hook.named.enabled=false config --add hook.named.event "$event"; done`, `git commit --allow-empty -m Control`},
	{"push of a submodule", `git init -q --bare .git/other; git init -q --initial-branch=main part; git -C part commit -q --allow-empty -m Part; git -C part push -q ../.git/other main; git -C part remote add origin ../.git/other; git -C part fetch -q
git -C part switch -qc tsune/j_1; git -C part commit -q --allow-empty -m Next; cp "$PROGRAM" part/.git/hooks/pre-push; git config -f .gitmodules submodule.part.path part; git config -f .gitmodules submodule.part.url ./part; git add .gitmodules; git update-index --add --cacheinfo "160000,$(git -C part rev-parse HEAD),part"
git -c core.hooksPath=/dev/null commit -qm Part; git config submodule.part.url ./part; git config push.recurseSubmodules on-demand`, `git push origin HEAD:refs/heads/control`},
	{"file system monitor", `git config core.fsmonitor "$PROGRAM"`, `git status`},
	{"filter", allFiles + `git config filter.named.clean "$PROGRAM"; git config filter.named.smudge "$PROGRAM"; git config filter.named.required true`, `git add README.md`},
	{"filter as a process", allFiles + `git config filter.named.process "$PROGRAM"; git config filter.named.required true`, `git add README.md`},
	{"filter of the worktree", allFiles + `git config extensions.worktreeConfig true; git config --worktree filter.named.clean "$PROGRAM"; git config --worktree filter.named.smudge "$PROGRAM"`, `git add README.md`},
	{"filter of an included file", allFiles + `git config -f .git/more filter.named.clean "$PROGRAM"; git config -f .git/more filter.named.smudge "$PROGRAM"; git config include.path more`, `git add README.md`},
	{"filter in other letters", `mkdir -p .git/info; echo '* filter=NaMed' > .git/info/attributes; printf '[FILTER "NaMed"]\n CLEAN = %s\n SMUDGE = %s\n' "$PROGRAM" "$PROGRAM" >> .git/config`, `git add README.md`},
	{"filter with dots", `mkdir -p .git/info; echo '* filter=a.b.c' > .git/info/attributes; git config filter.a.b.c.clean "$PROGRAM"; git config filter.a.b.c.smudge "$PROGRAM"`, `git add README.md`},
	{"LFS filter of another program", `mkdir -p .git/info; echo '* filter=lfs' > .git/info/attributes; git config filter.lfs.clean "$PROGRAM"; git config filter.lfs.smudge "$PROGRAM"; git config filter.lfs.required true`, `git add README.md`},
	{"external diff", `git config diff.external "$PROGRAM"`, `git diff`},
	{"diff of an attribute", allFiles + `git config diff.named.command "$PROGRAM"`, `git diff`},
	{"text conversion", allFiles + `git config diff.named.textconv "$PROGRAM"`, `git diff --no-ext-diff`},
	{"merge driver", allFiles + `git config merge.named.driver "$PROGRAM"`, `git stash -q; git switch -qc control HEAD~1; echo control > README.md; git commit -qam Control; echo other > README.md; git commit -qam Other; git switch -qc second HEAD~1; echo second > README.md; git commit -qam Second; git merge control`},
	{"signature", `git config commit.gpgSign true; git config log.showSignature true; git config gpg.program "$PROGRAM"`, `git commit --allow-empty -m Control`},
	{"signature by ssh", `git config commit.gpgSign true; git config gpg.format ssh; git config user.signingKey key::named; git config gpg.ssh.program "$PROGRAM"`, `git commit --allow-empty -m Control`},
	{"credential helper", `git config credential.helper "$PROGRAM"`, `printf 'protocol=https\nhost=forge.example.test\n\n' | git credential fill`},
	{"credential helper of an address", `git config credential.https://forge.example.test.helper "$PROGRAM"`, `printf 'protocol=https\nhost=forge.example.test\n\n' | git credential fill`},
	{"editor", `git config core.editor "$PROGRAM"; git config sequence.editor "$PROGRAM"`, `git commit --allow-empty`},
}

// Program writes a program that notes its start and then fails. started returns the first note since
// the last call, or "".
func Program(t *testing.T) (program string, started func() string) {
	t.Helper()
	folder := t.TempDir()
	program, notes := filepath.Join(folder, "program"), filepath.Join(folder, "notes")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+notes+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return program, func() string {
		body, err := os.ReadFile(notes)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = os.Remove(notes)
		line, _, _ := strings.Cut(string(body), "\n")
		return line
	}
}

// Plant gives the repository in directory the setting, with program as the one it names.
func (s Setting) Plant(t *testing.T, directory, program string, started func() string, environment ...string) {
	t.Helper()
	if output, err := Shell(t, directory, s.Script, append(environment, "PROGRAM="+program)...); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	started()
}

// Shell runs script in directory with a git that reads no settings of the machine.
func Shell(t *testing.T, directory, script string, environment ...string) (string, error) {
	t.Helper()
	command := exec.Command("sh", "-ec", script)
	command.Dir = directory
	command.Env = append([]string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=tester", "GIT_AUTHOR_EMAIL=tester@example.test", "GIT_COMMITTER_NAME=tester", "GIT_COMMITTER_EMAIL=tester@example.test",
	}, environment...)
	output, err := command.CombinedOutput()
	return string(output), err
}

const originOfCopy = "/the/origin/of/the/copy"

// Repository makes a job's workspace in a temporary folder: a clone on the branch tsune/j_1, with one
// commit that origin does not have, a changed file and a new one.
func Repository(t *testing.T) (directory, origin string) {
	t.Helper()
	root := CopyOf(t, "the workspace of a job", func(root string) {
		if output, err := Shell(t, root, `
git init -q --bare --initial-branch=main origin.git
git -C origin.git config receive.certNonceSeed seed
git init -q --initial-branch=main seed
cd seed
echo one > README.md; git add .; git commit -qm Start
echo two > README.md; git commit -qam Second
git push -q ../origin.git main
cd ..
rm -rf seed
git clone -q "$PWD/origin.git" work
cd work
git switch -qc tsune/j_1
echo feature > feature.txt; git add .; git commit -qm Feature
echo changed > README.md; echo new > untracked.txt
git remote set-url origin "`+originOfCopy+`"
`); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
	})
	directory, origin = filepath.Join(root, "work"), filepath.Join(root, "origin.git")
	config := filepath.Join(directory, ".git", "config")
	settings, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(strings.Replace(string(settings), originOfCopy, origin, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return directory, origin
}

// PartialClone makes a clone of origin's main that has the files of its commit and of no other one.
func PartialClone(t *testing.T, origin string) (directory string) {
	t.Helper()
	directory = t.TempDir()
	if output, err := Shell(t, directory, `
git -C "$ORIGIN" config uploadpack.allowFilter true
git -C "$ORIGIN" config uploadpack.allowAnySHA1InWant true
git clone -q --filter=blob:none "file://$ORIGIN" .
[ -n "$(git rev-list --objects --all --missing=print | grep '^?')" ]
`, "ORIGIN="+origin); err != nil {
		t.Fatalf("every object is there: %v\n%s", err, output)
	}
	return directory
}
