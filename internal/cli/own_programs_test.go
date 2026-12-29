//go:build darwin || linux

package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/sandboxtest"
)

func programIn(t *testing.T, folder, name string) (started func() bool) {
	t.Helper()
	mark := filepath.Join(canonicalFolder(t), "started")
	if err := os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\n: > '"+mark+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() bool {
		_, err := os.Lstat(mark)
		return err == nil
	}
}

func TestStartTakesNoProgramThatAStepCanChange(t *testing.T) {
	sandboxtest.Need(t)
	folder := newMachine(t)
	fakegh.Install(t, "octo")
	bin := canonicalFolder(t)
	path := bin + string(os.PathListSeparator) + os.Getenv("PATH")
	t.Setenv("PATH", path)
	writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+bin+"]\n")
	gh, ps := programIn(t, bin, "gh"), programIn(t, bin, "ps")
	server := startWithRunner(t)
	waitForRunner(t, server, folder, anyRunner)
	server.wait(t)
	if gh() || ps() {
		t.Errorf("Tsune started a program of a folder that a step can change: gh %t, ps %t", gh(), ps())
	}
	if warnings := linesWith(logOf(server), "warning", bin, "PATH", "sandbox.write"); len(warnings) != 1 {
		t.Errorf("%d warnings name %s, want one:\n%s", len(warnings), bin, logOf(server))
	}
}

func TestStartNamesAProgramThatIsOnlyALinkIntoAFolderOfTheSteps(t *testing.T) {
	sandboxtest.Need(t)
	folder := newMachine(t)
	tools, bin := canonicalFolder(t), canonicalFolder(t)
	started := programIn(t, tools, "gh")
	linkIn(t, filepath.Join(tools, "gh"), filepath.Join(bin, "gh"))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+tools+"]\n")
	code, output := run(t, "start")
	if code == 0 || started() {
		t.Errorf("code = %d and gh started = %t, want neither a start nor gh", code, started())
	}
	wantAll(t, output, "sandbox.write", tools, "gh")
}

func TestStepsKeepTheWholePATHOfTheRunner(t *testing.T) {
	n := newNamedFolders(t, nil, []string{"tools"})
	n.make(t, "tools")
	if err := os.WriteFile(n.path("tools/of-the-person"), []byte("#!/bin/sh\necho works\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", n.path("tools")+string(os.PathListSeparator)+os.Getenv("PATH"))
	options := &commandOptions{configPath: n.config, stderr: io.Discard}
	settings, err := loadRunnerConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	if settings, err = settings.TakeOwnEnvironment("gh"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(os.Getenv("PATH"), n.path("tools")) {
		t.Errorf("PATH of Tsune itself still has %s", n.path("tools"))
	}
	executor, err := newExecutor(t.Context(), options, settings)
	if err != nil {
		t.Fatal(err)
	}
	if output := n.run(t, executor, "of-the-person"); output != "works\n" {
		t.Errorf("a step got %q from a program of the person", output)
	}
}
