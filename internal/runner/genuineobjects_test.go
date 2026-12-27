package runner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func openGenuineObjects(t *testing.T, directory string) GenuineObjects {
	t.Helper()
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	objects, discard, err := git.OpenGenuineObjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(discard)
	return objects
}

func objectsOf(t *testing.T, objects GenuineObjects) string {
	t.Helper()
	var listed strings.Builder
	if stderr, err := objects.Run(t.Context(), &listed, "cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)"); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	return listed.String()
}

func TestGenuineObjectsHaveOnlyWhatWasCopied(t *testing.T) {
	t.Parallel()
	directory, _ := gittest.Repository(t)
	objects := openGenuineObjects(t, directory)
	if found := objectsOf(t, objects); found != "" {
		t.Errorf("a new repository has\n%s", found)
	}
	head := shell(t, directory, `git rev-parse HEAD`)
	if err := objects.TakeHistory(t.Context(), []string{head}, nil); err != nil {
		t.Fatal(err)
	}
	commits := strings.Fields(shell(t, directory, `git rev-list HEAD`))
	if history := objectsOf(t, objects); strings.Count(history, "\n") != len(commits) || strings.Count(history, " commit\n") != len(commits) {
		t.Errorf("the history has\n%s\nwant only the commits %s", history, commits)
	}
	file := shell(t, directory, `git rev-parse HEAD:README.md`)
	if err := objects.TakeObjects(t.Context(), []string{file}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(objectsOf(t, objects), file+" blob") {
		t.Errorf("there is no copy of %s", file)
	}
}

func TestAHistoryThatEndsEarlyIsNotCopied(t *testing.T) {
	t.Parallel()
	directory, origin := gittest.Repository(t)
	shell(t, directory, `for n in 1 2; do echo "$n" > n.txt; git add .; git commit -qm "$n"; done; git push -q origin HEAD:refs/heads/more`)
	shallow := filepath.Join(t.TempDir(), "clone")
	shell(t, directory, `git clone -q --depth=1 --branch=more "file://$ORIGIN" "$CLONE"`, "ORIGIN="+origin, "CLONE="+shallow)
	objects := openGenuineObjects(t, shallow)
	if err := objects.TakeHistory(t.Context(), []string{shell(t, shallow, `git rev-parse HEAD`)}, nil); err == nil {
		t.Error("a history that ends early was copied without an error")
	}
}

func TestAnObjectWithOtherContentIsNotCopiedUnderItsID(t *testing.T) {
	t.Parallel()
	directory, _ := gittest.Repository(t)
	id := shell(t, directory, `git rev-parse HEAD:README.md`)
	other := shell(t, directory, `id=$(echo other | git hash-object -w --stdin); git tag other "$id"; echo "$id"`)
	gittest.PackedObjectWithOtherContent(t, directory, id, other, false)
	objects := openGenuineObjects(t, directory)
	_ = objects.TakeObjects(t.Context(), []string{id})
	if strings.Contains(objectsOf(t, objects), id) {
		t.Errorf("there is a copy of %s", id)
	}
}

func TestADamagedFolderIsNotCopied(t *testing.T) {
	t.Parallel()
	directory, _ := gittest.Repository(t)
	for _, test := range []struct {
		name, entries string
		damaged       bool
	}{
		{"entries out of order", `entry 100644 b "$file"; entry 100644 a "$file"`, true},
		{"a folder before a file that comes first", `entry 40000 a "$folder"; entry 100644 a.txt "$file"`, true},
		{"the same name twice", `entry 100644 a "$file"; entry 100644 a "$file"`, true},
		{"a file and a folder with the same name", `entry 100644 a "$file"; entry 100644 a.txt "$file"; entry 40000 a "$folder"`, true},
		{"an empty name", `entry 40000 "" "$folder"`, true},
		{"a name with a slash", `entry 100644 a/b "$file"`, true},
		{"a folder after a file that comes first", `entry 100644 a.txt "$file"; entry 40000 a "$folder"; entry 100644 a0 "$file"`, false},
		{"modes that start with a zero", `entry 100644 .gitattributes "$file"; entry 040000 a "$folder"`, false},
		{"files with settings of git", `entry 100644 .gitattributes "$file"; entry 100644 .gitmodules "$file"`, false},
		{"no entries", `:`, false},
	} {
		tree := shell(t, directory, `
file=$(git rev-parse HEAD:README.md); folder=$(git rev-parse "HEAD^{tree}")
entry() { printf '%s %s\0' "$1" "$2"; echo "$3" | xxd -r -p; }
{ `+test.entries+`; } | git hash-object -t tree -w --stdin --literally`)
		if err := openGenuineObjects(t, directory).TakeObjects(t.Context(), []string{tree}); (err != nil) != test.damaged {
			t.Errorf("%s: err = %v, want an error: %v", test.name, err, test.damaged)
		}
	}
}

func TestTheHistoryOfAShallowCloneLeavesTheCloneShallow(t *testing.T) {
	t.Parallel()
	_, origin := gittest.Repository(t)
	person := t.TempDir()
	shell(t, person, `git clone -q "$ORIGIN" .; for n in 1 2 3; do echo "$n" > n.txt; git add .; git commit -qm "$n"; done; git push -q origin main`, "ORIGIN="+origin)
	served := gittest.NewForge(t, origin)
	directory := filepath.Join(t.TempDir(), "clone")
	shell(t, person, `git clone -q --depth=1 "file://$ORIGIN" "$CLONE"`, "ORIGIN="+origin, "CLONE="+directory)
	commit := shell(t, directory, `git rev-parse HEAD`)
	shell(t, person, `echo later > later.txt; git add .; git commit -qm Later; git push -q origin main`)
	workspace := gitWorkspace(t, directory)
	workspace.Environment = append(workspace.Environment, served.Environment...)
	workspace.Repository = gittest.ForgeRepository
	opened := openGit(t, workspace)
	git := StepGit{workspaceGit: opened, config: filepath.Join(opened.folder, "config")}
	if !git.IsShallow() {
		t.Fatal("the clone is not shallow")
	}
	shell(t, directory, `touch .git/shallow.lock`)
	const ends = `cat .git/shallow; git rev-list --count HEAD`
	before := shell(t, directory, ends)
	if got, err := git.FetchHistory(t.Context(), commit); err != nil || got != commit {
		t.Fatalf("got = %s, err = %v, want %s", got, err, commit)
	}
	if after := shell(t, directory, ends); after != before {
		t.Errorf("the clone has %q, want %q", after, before)
	}
	var seen strings.Builder
	if stderr, err := git.Run(t.Context(), &seen, "rev-list", "HEAD"); err != nil || strings.TrimSpace(seen.String()) != shell(t, person, `git rev-list HEAD~1`) {
		t.Errorf("git sees %q, err = %v, stderr = %s, want the whole history", seen.String(), err, stderr)
	}
	if later := shell(t, person, `git rev-parse HEAD`); strings.Contains(shell(t, directory, `git cat-file --batch-all-objects --batch-check`), later) {
		t.Error("the clone has a newer commit")
	}
}

func TestEachCallOfGitInAStepEnds(t *testing.T) {
	directory, _ := gittest.Repository(t)
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	objects, discard, err := git.OpenGenuineObjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer discard()
	file := shell(t, directory, `git rev-parse HEAD:README.md`)
	limit := stepGitTimeout
	stepGitTimeout = 200 * time.Millisecond
	t.Cleanup(func() { stepGitTimeout = limit })
	shell(t, directory, `f=".git/objects/$(echo "$ID" | cut -c 1-2)/$(echo "$ID" | cut -c 3-)"; rm -f .git/objects/pack/*; mkdir -p "$(dirname "$f")"; rm -f "$f"; mkfifo "$f"`, "ID="+file)
	for name, run := range map[string]func() error{
		"a command": func() error {
			_, err := git.Run(t.Context(), io.Discard, "cat-file", "blob", file)
			return err
		},
		"a copy": func() error { return objects.TakeObjects(t.Context(), []string{file}) },
	} {
		start := time.Now()
		if err := run(); err == nil {
			t.Errorf("%s: no error", name)
		}
		if took := time.Since(start); took < stepGitTimeout || took > 10*time.Second {
			t.Errorf("%s ended after %s", name, took)
		}
	}
}

func TestAStoppedCopyLeavesNoFolder(t *testing.T) {
	directory, _ := gittest.Repository(t)
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := git.OpenGenuineObjects(ctx); err == nil {
		t.Error("no error")
	}
	remove()
	if left, err := os.ReadDir(temporary); err != nil || len(left) != 0 {
		t.Errorf("left = %v, err = %v", left, err)
	}
}
