//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

const namesFactory = "server:\n  factory: factory\n"

func wantRefusedWrite(t *testing.T, code int, stderr string, names ...string) {
	t.Helper()
	if code != 2 || strings.Contains(stderr, "runner connecting to") {
		t.Fatalf("the runner started: exit code = %d, stderr = %q", code, stderr)
	}
	for _, want := range append(names, "sandbox.write", "Name another folder") {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr %q lacks %q", stderr, want)
		}
	}
}

func canonicalFolder(t *testing.T) string {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

func linkIn(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerStartRefusesToLetAStepWriteTheFactory(t *testing.T) {
	const pipeline = "pipelines/default.yaml"
	for _, test := range []struct {
		name, write, names string
		prepare            func(t *testing.T, folder string)
	}{
		{"the factory", "factory", "factory", func(t *testing.T, folder string) { writeConfigFile(t, folder, "factory/"+pipeline, "") }},
		{"a factory that is not there yet", "factory", "factory", nil},
		{"a folder in the factory", "factory/pipelines", "factory", func(t *testing.T, folder string) { writeConfigFile(t, folder, "factory/"+pipeline, "") }},
		{"a file in the factory", "factory/" + pipeline, "factory", func(t *testing.T, folder string) { writeConfigFile(t, folder, "factory/"+pipeline, "") }},
		{"a factory with another name", "ours", "ours", func(t *testing.T, folder string) {
			writeConfigFile(t, folder, "config.yaml", "server:\n  factory: ours\n")
		}},
		{"the folder that the factory links to", "real", "real", func(t *testing.T, folder string) {
			writeConfigFile(t, folder, "real/"+pipeline, "")
			linkIn(t, "real", filepath.Join(folder, "factory"))
		}},
		{"the folder around the one that the factory links to", "around", "around/real", func(t *testing.T, folder string) {
			writeConfigFile(t, folder, "around/real/"+pipeline, "")
			linkIn(t, "around/real", filepath.Join(folder, "factory"))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			folder := newRunnerFolder(t)
			writeConfigFile(t, folder, "config.yaml", namesFactory)
			if test.prepare != nil {
				test.prepare(t, folder)
			}
			path := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+"  write: ["+test.write+"]\n")
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var stderr bytes.Buffer
			code := Execute(ctx, []string{"runner", "start", "--config=" + path}, strings.NewReader(""), io.Discard, &stderr, "test")
			wantRefusedWrite(t, code, stderr.String(), filepath.Join(folder, test.write), filepath.Join(folder, test.names))
		})
	}
	t.Run("a link to the factory", func(t *testing.T) {
		folder := newRunnerFolder(t)
		writeConfigFile(t, folder, "config.yaml", namesFactory)
		writeConfigFile(t, folder, "factory/"+pipeline, "")
		linkIn(t, filepath.Join(folder, "factory"), filepath.Join(folder, "to-factory"))
		path := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+"  write: [to-factory]\n")
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		var stderr bytes.Buffer
		code := Execute(ctx, []string{"runner", "start", "--config=" + path}, strings.NewReader(""), io.Discard, &stderr, "test")
		wantRefusedWrite(t, code, stderr.String(), filepath.Join(folder, "factory"))
	})
}

func TestARunnerClosesTheFactoryOfAHomeRepositoryWhenItsConfigDoesNotLoad(t *testing.T) {
	for _, write := range []string{"factory", "factory/pipelines", "home"} {
		t.Run(write, func(t *testing.T) {
			folder := newRunnerFolder(t)
			writeConfigFile(t, folder, "config.yaml", namesFactory+"forges:\n  - {host: git.example.test, kind: forgejo, handle: bot, repositories: [a/b], token_env: OUR_UNSET_TOKEN}\n")
			linkIn(t, "home/factory", filepath.Join(folder, "factory"))
			writeConfigFile(t, folder, "home/factory/pipelines/default.yaml", "")
			warnings, err := warningsAtStart(t, folder, "  write: ["+write+"]\n")
			if !strings.Contains(strings.Join(warnings, ""), "config.yaml does not load") {
				t.Fatalf("warnings = %q, want a config.yaml that does not load", warnings)
			}
			if err == nil {
				t.Fatalf("the runner starts with sandbox.write: [%s]", write)
			}
			wantAll(t, err.Error(), "sandbox.write", filepath.Join(folder, "home", "factory"), "Name another folder")
		})
	}
}

func TestNoRunnerStartsWhenAStepCouldWriteOrMakeAFactoryFileBesideItsSettings(t *testing.T) {
	for _, name := range append(namesOfTheLoader(t), "factory") {
		for what, test := range map[string]struct {
			write   string
			prepare func(t *testing.T, folder string)
		}{
			"itself, before it exists":     {name, nil},
			"a path in it that is not yet": {name + "/new/file", nil},
			"a merge policy in it":         {name + "/merge-policy.md", func(t *testing.T, folder string) { writeConfigFile(t, folder, name+"/ours.md", "") }},
			"the place that a link names":  {"real", func(t *testing.T, folder string) { linkIn(t, "real", filepath.Join(folder, name)) }},
			"the folder around that place": {"around", func(t *testing.T, folder string) { linkIn(t, "around/real", filepath.Join(folder, name)) }},
			"the folder of a link to it":   {"to-here/" + name, func(t *testing.T, folder string) { linkIn(t, folder, filepath.Join(folder, "to-here")) }},
		} {
			t.Run(name+", "+what, func(t *testing.T) {
				folder := newRunnerFolder(t)
				writeConfigFile(t, folder, "config.yaml", namesFactory)
				if test.prepare != nil {
					test.prepare(t, folder)
				}
				_, err := warningsAtStart(t, folder, "  write: ["+test.write+"]\n")
				if err == nil {
					t.Fatalf("the runner starts with sandbox.write: [%s]", test.write)
				}
				wantAll(t, err.Error(), "sandbox.write", folder, "Name another folder")
			})
		}
	}
}

func inARun(t *testing.T, folder, settings, script string) (warnings string) {
	t.Helper()
	t.Setenv("TSUNE_READ_TOKEN", "fixture-read")
	path := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+settings)
	var stderr bytes.Buffer
	executor, err := executorOf(t, &commandOptions{configPath: path, stderr: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	result := executor.Execute(t.Context(), runnerv1.RunRequest{
		RunID: "run_0123456789abcdef01234567", JobID: "check", Pipeline: "default", Repository: "owner/repo", Branch: "tsune/test",
		Steps:         []runnerv1.Step{{Name: "try", Run: script}},
		TimeoutMillis: time.Minute.Milliseconds(), GitName: "bot", GitEmail: "bot@example.test",
	})
	if result.State != runner.StateSucceeded {
		t.Fatalf("result = %+v", result)
	}
	return stderr.String()
}

func TestAStepWithAFolderBesideTheSettingsMakesNoFactoryFileThere(t *testing.T) {
	folder := newRunnerFolder(t)
	writeConfigFile(t, folder, "config.yaml", namesFactory)
	writeConfigFile(t, folder, "cache/file", "")
	names := append(namesOfTheLoader(t), "factory")
	var script strings.Builder
	fmt.Fprintf(&script, "cd '%s'/cache && echo kept > written && cd ..\n", folder)
	for _, name := range names {
		fmt.Fprintf(&script, "(mkdir %[1]s; mkdir -p %[1]s/new; echo planted > %[1]s; ln -s cache %[1]s; mv cache %[1]s) || true\n", name)
	}
	inARun(t, folder, "  read: [.]\n  write: [cache]\n", script.String())
	if body, err := os.ReadFile(filepath.Join(folder, "cache", "written")); err != nil || string(body) != "kept\n" {
		t.Errorf("the step wrote %q beside the settings (%v), want its cache to work", body, err)
	}
	for _, name := range names {
		wantAbsent(t, filepath.Join(folder, name))
	}
}

func TestAStepReadsAFolderOfThePersonThatIsALinkAndWritesNone(t *testing.T) {
	settings := newRunnerFolder(t)
	home, disk, output := canonicalFolder(t), canonicalFolder(t), canonicalFolder(t)
	t.Setenv("HOME", home)
	folder := filepath.Join(home, ".tsune")
	var names []string
	for _, name := range append(namesOfTheLoader(t), "factory") {
		if !strings.Contains(name, ".") {
			names = append(names, name)
		}
	}
	var script strings.Builder
	for _, name := range append(names, "more") {
		body := "the text of " + name + ";\n"
		file := writeConfigFile(t, disk, name+"/file", body)
		linkIn(t, filepath.Join(disk, name), filepath.Join(folder, name))
		fmt.Fprintf(&script, "cat '%[1]s' >> '%[2]s/seen' || true\n(echo planted >> '%[1]s'; echo planted > '%[1]s.new') || true\n", file, output)
	}
	inARun(t, settings, "  read: ["+strconv.Quote(disk)+"]\n  write: ["+strconv.Quote(output)+"]\n", script.String())
	seen, err := os.ReadFile(filepath.Join(output, "seen"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !strings.Contains(string(seen), "the text of "+name+";") {
			t.Errorf("a step cannot read the folder that %s leads to", name)
		}
	}
	if strings.Contains(string(seen), "the text of more;") {
		t.Error("a step read a folder that a link with another name leads to")
	}
	for _, name := range append(names, "more") {
		if got := contents(t, filepath.Join(disk, name)); len(got) != 1 || got["file"] != "the text of "+name+";\n" {
			t.Errorf("after the step, the folder that %s leads to holds %q", name, got)
		}
		if _, err := warningsAtStart(t, settings, "  write: ["+strconv.Quote(filepath.Join(disk, name))+"]\n"); err == nil || !strings.Contains(err.Error(), filepath.Join(disk, name)) {
			t.Errorf("a runner with sandbox.write on the folder that %s leads to: err = %v, want a refusal", name, err)
		}
	}
}

func copyOfTsune(t *testing.T, path string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	from, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
}

func startTsune(t *testing.T, program, config string) (code int, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program, "runner", "start", "--config="+config)
	command.Env = append(os.Environ(), asTsuneEnv+"=1")
	command.Cancel = func() error { return command.Process.Signal(os.Interrupt) }
	command.WaitDelay = 5 * time.Second
	var said bytes.Buffer
	command.Stderr = &said
	if err := command.Run(); command.ProcessState == nil {
		t.Fatal(err)
	}
	return command.ProcessState.ExitCode(), said.String()
}

func TestRunnerStartRefusesToLetAStepWriteTsune(t *testing.T) {
	for _, test := range []struct{ name, program, write, names string }{
		{"the folder of the program", "real/bin/tsune", "real/bin", "real/bin/tsune"},
		{"the folder around it", "real/bin/tsune", "real", "real/bin/tsune"},
		{"the program", "real/bin/tsune", "real/bin/tsune", "real/bin/tsune"},
		{"a link to the folder", "real/bin/tsune", "to-bin", "real/bin/tsune"},
		{"the folder that a link leads to", "links/tsune", "real/bin", "real/bin/tsune"},
		{"the folder of the link", "links/tsune", "links", "links/tsune"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.write == "links" && runtime.GOOS != "darwin" {
				t.Skip("Linux does not tell a program which link started it")
			}
			folder, programs := newRunnerFolder(t), canonicalFolder(t)
			copyOfTsune(t, filepath.Join(programs, "real", "bin", "tsune"))
			linkIn(t, filepath.Join(programs, "real", "bin", "tsune"), filepath.Join(programs, "links", "tsune"))
			linkIn(t, filepath.Join(programs, "real", "bin"), filepath.Join(programs, "to-bin"))
			config := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+"  write: ["+strconv.Quote(filepath.Join(programs, test.write))+"]\n")
			code, stderr := startTsune(t, filepath.Join(programs, test.program), config)
			names := []string{filepath.Join(programs, test.names)}
			if test.write != "to-bin" {
				names = append(names, filepath.Join(programs, test.write))
			}
			wantRefusedWrite(t, code, stderr, names...)
		})
	}
}

func TestAStepReadsTheFactoryAndRunsTsune(t *testing.T) {
	folder, output := newRunnerFolder(t), canonicalFolder(t)
	t.Setenv("TSUNE_READ_TOKEN", "fixture-read")
	writeConfigFile(t, folder, "factory/file", "# the text of factory/file\n")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+"  read: [factory, "+strconv.Quote(filepath.Dir(executable))+"]\n  write: ["+strconv.Quote(output)+"]\n")
	var stderr bytes.Buffer
	executor, err := executorOf(t, &commandOptions{configPath: path, stderr: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(output, "seen")
	result := executor.Execute(t.Context(), runnerv1.RunRequest{
		RunID: "run_0123456789abcdef01234567", JobID: "check", Pipeline: "default", Repository: "owner/repo", Branch: "tsune/test",
		Steps:         []runnerv1.Step{{Name: "read", Run: "cat '" + filepath.Join(folder, "factory", "file") + "' > '" + seen + "' && " + asTsuneEnv + "=1 '" + executable + "' --help >> '" + seen + "'"}},
		TimeoutMillis: time.Minute.Milliseconds(), GitName: "bot", GitEmail: "bot@example.test",
	})
	body, err := os.ReadFile(seen)
	if err != nil || result.State != runner.StateSucceeded || !strings.HasPrefix(string(body), "# the text of factory/file\n") || !strings.Contains(string(body), "Usage:") {
		t.Fatalf("result = %+v, the step read %q, %v", result, body, err)
	}
	if strings.Contains(stderr.String(), "warning") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func warningsAtStart(t *testing.T, folder, settings string) (found []string, refusal error) {
	t.Helper()
	t.Setenv("TSUNE_READ_TOKEN", "fixture-read")
	path := writeConfigFile(t, folder, "runner.yaml", sandboxedRunnerBody+settings)
	var stderr bytes.Buffer
	_, refusal = executorOf(t, &commandOptions{configPath: path, stderr: &stderr})
	for line := range strings.Lines(stderr.String()) {
		if strings.Contains(line, "warning") {
			found = append(found, line)
		}
	}
	return found, refusal
}

func warningsOf(t *testing.T, folder, settings string) []string {
	t.Helper()
	found, err := warningsAtStart(t, folder, settings)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestARunnerRefusesOnLinuxAndWarnsOnceOnMacOSWhenNoStepCanRunTsune(t *testing.T) {
	folder := newRunnerFolder(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, _, err = sandbox.Follow(executable)
	if err != nil {
		t.Fatal(err)
	}
	for name, closed := range map[string]string{"the folder of tsune": filepath.Dir(executable), "tsune": executable} {
		settings := "  deny: [" + strconv.Quote(closed) + "]\n"
		if runtime.GOOS == "linux" {
			_, err := warningsAtStart(t, folder, settings)
			if err == nil {
				t.Errorf("%s in sandbox.deny: the runner started, but each step starts through tsune", name)
				continue
			}
			for _, want := range []string{"sandbox: no step can ", executable, closed, "Each step starts through this program", "another folder"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s in sandbox.deny: the refusal %q lacks %q", name, err, want)
				}
			}
			continue
		}
		found := warningsOf(t, folder, settings)
		if len(found) != 1 {
			t.Errorf("%s in sandbox.deny gives the warnings %q, want one", name, found)
			continue
		}
		for _, want := range []string{"tsune: warning: ", "no step can run " + executable, closed, "another folder"} {
			if !strings.Contains(found[0], want) {
				t.Errorf("the warning %q lacks %q", found[0], want)
			}
		}
	}
	if found := warningsOf(t, folder, "  deny: [private]\n"); len(found) != 0 {
		t.Errorf("a tsune that each step can run gives %q", found)
	}
}

func TestARunnerWarnsOnceThatSandboxDenyNamesNothing(t *testing.T) {
	folder := newRunnerFolder(t)
	for _, name := range []string{"config.yaml", "state"} {
		if err := os.RemoveAll(filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	linkIn(t, "private", filepath.Join(folder, "to-private"))
	if found := warningsOf(t, folder, "  deny: [private, to-private]\n"); len(found) != 0 {
		t.Errorf("entries that exist give %q", found)
	}
	missing := filepath.Join(folder, "privat")
	found := warningsOf(t, folder, "  deny: [private, privat]\n")
	if len(found) != 1 {
		t.Fatalf("an entry that does not exist gives the warnings %q, want one", found)
	}
	for _, want := range []string{"tsune: warning: sandbox.deny: ", missing + " does not exist"} {
		if !strings.Contains(found[0], want) {
			t.Errorf("the warning %q lacks %q", found[0], want)
		}
	}
}
