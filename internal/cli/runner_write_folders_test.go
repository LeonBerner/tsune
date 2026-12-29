//go:build darwin || linux

package cli

import (
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/api/runner/sdk"
	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

const textOfAnotherFolder = "the text of another folder"

type namedFolders struct {
	folder, another, output, config string
	runs                            int
}

func newNamedFolders(t *testing.T, read, write []string) *namedFolders {
	t.Helper()
	n := &namedFolders{folder: newRunnerFolder(t), another: canonicalFolder(t), output: canonicalFolder(t)}
	t.Setenv("HOME", canonicalFolder(t))
	for _, name := range []string{"file", "inner/file"} {
		writeConfigFile(t, n.another, name, textOfAnotherFolder+"\n")
	}
	list := func(paths []string) string {
		var quoted []string
		for _, path := range paths {
			quoted = append(quoted, strconv.Quote(path))
		}
		return "[" + strings.Join(quoted, ", ") + "]\n"
	}
	n.config = writeConfigFile(t, n.folder, "runner.yaml", sandboxedRunnerBody+"  read: "+list(read)+"  write: "+list(append(write, n.output)))
	return n
}

func (n *namedFolders) path(name string) string { return filepath.Join(n.folder, name) }

func (n *namedFolders) realPath(t *testing.T, name string) string {
	t.Helper()
	resolved, _, err := sandbox.Follow(n.path(name))
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func (n *namedFolders) pathInAStep(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "linux" {
		return n.realPath(t, name)
	}
	return n.path(name)
}

func (n *namedFolders) make(t *testing.T, folders ...string) {
	t.Helper()
	for _, name := range folders {
		if err := os.MkdirAll(n.path(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func (n *namedFolders) start(t *testing.T) (sdk.Executor, error) {
	t.Helper()
	return executorOf(t, &commandOptions{configPath: n.config, stderr: io.Discard})
}

func (n *namedFolders) mustStart(t *testing.T) sdk.Executor {
	t.Helper()
	executor, err := n.start(t)
	if err != nil {
		t.Fatalf("the runner did not start: %v", err)
	}
	return executor
}

func (n *namedFolders) run(t *testing.T, executor sdk.Executor, script string) string {
	t.Helper()
	n.runs++
	output := filepath.Join(n.output, "run"+strconv.Itoa(n.runs))
	script = strings.NewReplacer("$FOLDER", n.folder, "$ANOTHER", n.another).Replace(script)
	result := executor.Execute(t.Context(), runnerv1.RunRequest{
		RunID: "run_" + strings.Repeat("0", 23) + strconv.Itoa(n.runs), JobID: "check", Pipeline: "default", Repository: "owner/repo", Branch: "tsune/test",
		Steps:         []runnerv1.Step{{Name: "try", Run: "exec > '" + output + "' 2>&1\nset +e\n" + script + "\ntrue"}},
		TimeoutMillis: time.Minute.Milliseconds(), GitName: "bot", GitEmail: "bot@example.test",
	})
	body, err := os.ReadFile(output)
	if result.State != runner.StateSucceeded || err != nil {
		t.Fatalf("the step ended with %+v and wrote %q (%v)", result, body, err)
	}
	return string(body)
}

func filesIn(t *testing.T, folder string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			files[path] = ""
			return err
		}
		body, err := os.ReadFile(path)
		files[path] = string(body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func (n *namedFolders) staysClosed(t *testing.T, executor sdk.Executor, when, path string) {
	t.Helper()
	before := filesIn(t, n.another)
	path = "'" + path + "'"
	output := n.run(t, executor, "cat "+path+" "+path+"/file\necho new > "+path+"/new\necho more >> "+path+"/file\necho more >> "+path+"\nmkdir "+path+"/made\nrm "+path+"/file")
	if strings.Contains(output, textOfAnotherFolder) {
		t.Errorf("%s, a step read a folder that runner.yaml does not name", when)
	}
	if after := filesIn(t, n.another); !maps.Equal(after, before) {
		t.Errorf("%s, a step changed a folder that runner.yaml does not name: %q, want %q", when, after, before)
	}
}

func (n *namedFolders) staysNamed(t *testing.T, executor sdk.Executor, setting, path, script string) {
	t.Helper()
	names := slices.Compact([]string{n.path(path), n.realPath(t, path)})
	n.run(t, executor, script)
	for _, name := range names {
		n.staysClosed(t, executor, "in the next run", name)
	}
	executor, err := n.start(t)
	if err == nil {
		for _, name := range names {
			n.staysClosed(t, executor, "after a new start", name)
		}
	} else if !strings.Contains(err.Error(), setting) || !strings.Contains(err.Error(), n.folder) {
		t.Errorf("the message %q names neither %s nor the path", err, setting)
	}
}

func TestAFolderOfTheSandboxStaysTheOneThatThePersonNamed(t *testing.T) {
	const read, write = "sandbox.read", "sandbox.write"
	for _, test := range []struct {
		name          string
		setting       string
		read, write   []string
		folders       []string
		links         map[string]string
		step          string
		path          string
		mayNeverStart bool
	}{
		{name: "a write folder that is not there yet", setting: write, write: []string{"work"},
			step: "ln -s $ANOTHER $FOLDER/work", path: "work"},
		{name: "a write folder that is not there yet, and a link from the run", setting: write, write: []string{"work"},
			step: "ln -s $ANOTHER link && mv link $FOLDER/work", path: "work"},
		{name: "a write folder that is empty", setting: write, write: []string{"work"}, folders: []string{"work"},
			step: "rm -rf $FOLDER/work; ln -s $ANOTHER $FOLDER/work", path: "work"},
		{name: "a write folder that moves into the run", setting: write, write: []string{"work"}, folders: []string{"work/inner"},
			step: "mv $FOLDER/work moved; ln -s $ANOTHER $FOLDER/work", path: "work"},
		{name: "a write folder that moves into another one", setting: write, write: []string{"work", "other"}, folders: []string{"work", "other"},
			step: "mv $FOLDER/work $FOLDER/other/moved; ln -s $ANOTHER $FOLDER/work", path: "work"},
		{name: "a file in sandbox.write", setting: write, write: []string{"settings"}, links: map[string]string{"settings": ""},
			step: "ln -sf $ANOTHER/file $FOLDER/settings", path: "settings"},
		{name: "a write folder in another one", setting: write, write: []string{"work", "work/cache"}, folders: []string{"work/cache"},
			step: "rm -rf $FOLDER/work/cache; ln -s $ANOTHER $FOLDER/work/cache", path: "work/cache"},
		{name: "a write folder in another one, that is not there yet", setting: write, write: []string{"work", "work/cache"}, folders: []string{"work"},
			step: "ln -s $ANOTHER $FOLDER/work/cache", path: "work/cache"},
		{name: "a folder between two write folders", setting: write, write: []string{"work", "work/tool/inner"}, folders: []string{"work/tool/inner"},
			step: "mv $FOLDER/work/tool $FOLDER/work/old; ln -s $ANOTHER $FOLDER/work/tool", path: "work/tool/inner"},
		{name: "the folder that a link of the person leads to", setting: write, write: []string{"link"}, folders: []string{"real"}, links: map[string]string{"link": "real"},
			step: "rm -rf $FOLDER/real; ln -s $ANOTHER $FOLDER/real", path: "link"},
		{name: "a link of the person in a write folder", setting: write, write: []string{"work", "work/link"}, folders: []string{"work", "real"}, links: map[string]string{"work/link": "real"},
			step: "rm $FOLDER/work/link; ln -s $ANOTHER $FOLDER/work/link", path: "work/link", mayNeverStart: true},
		{name: "a read folder in a write folder", setting: read, read: []string{"work/docs"}, write: []string{"work"}, folders: []string{"work/docs"},
			step: "rm -rf $FOLDER/work/docs; ln -s $ANOTHER $FOLDER/work/docs", path: "work/docs"},
		{name: "a read folder in a write folder, that is not there yet", setting: read, read: []string{"work/docs"}, write: []string{"work"}, folders: []string{"work"},
			step: "ln -s $ANOTHER $FOLDER/work/docs", path: "work/docs"},
		{name: "a link of the person from sandbox.read into a write folder", setting: read, read: []string{"link"}, write: []string{"work"}, folders: []string{"work/docs"}, links: map[string]string{"link": "work/docs"},
			step: "rm -rf $FOLDER/work/docs; ln -s $ANOTHER $FOLDER/work/docs", path: "link"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newNamedFolders(t, test.read, test.write)
			n.make(t, test.folders...)
			for name, target := range test.links {
				if target == "" {
					writeConfigFile(t, n.folder, name, "")
				} else {
					linkIn(t, n.path(target), n.path(name))
				}
			}
			executor, err := n.start(t)
			if err != nil {
				if !test.mayNeverStart || !strings.Contains(err.Error(), test.setting) || !strings.Contains(err.Error(), n.folder) {
					t.Fatalf("the runner did not start: %v", err)
				}
				return
			}
			n.staysNamed(t, executor, test.setting, test.path, test.step)
		})
	}
}

func TestTheFoldersOfAPersonWorkAfterEachStart(t *testing.T) {
	n := newNamedFolders(t, []string{"docs", "to-docs"}, []string{"work", "work/cache", "to-real", "to-real/inner", "settings"})
	n.make(t, "docs", "work/cache", "real/inner")
	writeConfigFile(t, n.folder, "docs/file", "the text of the docs\n")
	writeConfigFile(t, n.folder, "settings", "")
	linkIn(t, n.path("docs"), n.path("to-docs"))
	linkIn(t, n.path("real"), n.path("to-real"))
	writable := []string{"work", "work/cache", "to-real", "to-real/inner"}
	for start := range 3 {
		executor := n.mustStart(t)
		script := "set -e\ncat $FOLDER/docs/file '" + n.pathInAStep(t, "to-docs") + "/file'\necho start" + strconv.Itoa(start) + " >> $FOLDER/settings\n"
		for _, name := range writable {
			script += "cd '" + n.pathInAStep(t, name) + "'\nrm -f file link outside\necho start" + strconv.Itoa(start) + " > new && mv new file\nln -s file link\nln -s $ANOTHER outside\ncat link\n"
		}
		want := strings.Repeat("the text of the docs\n", 2) + strings.Repeat("start"+strconv.Itoa(start)+"\n", len(writable))
		if output := n.run(t, executor, script); output != want {
			t.Fatalf("start %d: the step wrote %q, want %q", start, output, want)
		}
	}
	for _, name := range []string{"work/file", "work/cache/file", "real/file", "real/inner/file"} {
		if body, err := os.ReadFile(n.path(name)); err != nil || string(body) != "start2\n" {
			t.Errorf("%s has %q (%v)", name, body, err)
		}
	}
	if body, err := os.ReadFile(n.path("settings")); err != nil || string(body) != "start0\nstart1\nstart2\n" {
		t.Errorf("the file in sandbox.write has %q (%v)", body, err)
	}
}

func TestACheckOfTheRunnerMakesNoWriteFolder(t *testing.T) {
	n := newNamedFolders(t, nil, []string{"work"})
	// No forge has this address, so the check ends before it reaches one.
	_, output := run(t, "runner", "check", "--config", n.config, "--repo", "127.0.0.1:1/owner/repo")
	if _, err := os.Lstat(n.path("work")); err == nil {
		t.Errorf("the check made %s", n.path("work"))
	}
	wantAll(t, output, "sandbox.write", n.path("work"), "when it starts", "no forge is configured")
}

func TestACheckOfTheRunnerRefusesALoginThatAStepCanChange(t *testing.T) {
	n := newNamedFolders(t, nil, nil)
	skills := filepath.Join(os.Getenv("HOME"), ".claude", "skills")
	if err := os.MkdirAll(skills, 0o700); err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, n.folder, "runner.yaml", "login: {copy: [.claude/skills]}\n"+sandboxedRunnerBody+"  write: ["+filepath.Dir(skills)+"]\n")
	code, output := run(t, "runner", "check", "--config", n.config, "--repo", "127.0.0.1:1/owner/repo")
	if code == 0 {
		t.Error("the check passed")
	}
	wantAll(t, output, "login.copy", ".claude/skills", "sandbox.write", filepath.Dir(skills))
}
