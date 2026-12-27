package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func writePrograms(t *testing.T, folder, body string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheScannerIsTheOneThatIsInstalledOnTheRunner(t *testing.T) {
	for name, path := range map[string]string{
		"with the scripts of the run":    "$RUN/scripts:$PATH",
		"with another folder of the run": "$RUN/other:$PATH",
		"with an empty entry in PATH":    ":$PATH",
		"with a relative folder in PATH": ".git:$PATH",
		"with files in the home folder":  "$PATH",
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := pushStep(t)
			installed, notes := t.TempDir(), t.TempDir()
			seen, started, home := filepath.Join(notes, "seen"), filepath.Join(notes, "started"), filepath.Join(notes, "home")
			for _, folder := range []string{filepath.Join(control, "scripts"), filepath.Join(control, "other")} {
				writePrograms(t, folder, `echo "$0" >> '`+started+`'`, "sh", "team-scan", "cat")
			}
			for _, folder := range []string{".", ".git"} {
				writePrograms(t, folder, `echo "$0" >> '`+started+`'`, "team-scan", "cat")
			}
			settings := t.TempDir()
			writeControlFiles(t, settings, map[string]string{"settings": "of a step"})
			t.Setenv("HOME", settings)
			t.Setenv("XDG_CONFIG_HOME", settings)
			writePrograms(t, installed, `ls -A "$HOME" > '`+home+`' 2>&1; cat "${XDG_CONFIG_HOME:-$HOME/.config}/settings" >> '`+home+`'; cat > '`+seen+`'; git rev-parse "$TSUNE_BASE_REF^{commit}" >> '`+seen+`'; exit 1`, "team-scan")
			t.Setenv("PATH", strings.NewReplacer("$RUN", control, "$PATH", installed+string(os.PathListSeparator)+os.Getenv("PATH")).Replace(path))
			setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "team-scan --strict" })
			before, base := forgeRefs(t, remote), runGitCLI(t, remote, "rev-parse", "refs/heads/main")
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if said := lastLine(stderr); !strings.Contains(said, "does not pass the scanner (exit status 1)") {
				t.Errorf("the last line is %q, want what the installed scanner says", said)
			}
			if body, err := os.ReadFile(started); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("err = %v, programs of a step ran:\n%s", err, body)
			}
			if body, err := os.ReadFile(home); err != nil || len(body) != 0 {
				t.Errorf("err = %v, the scanner has a home folder with\n%s\nwant an empty one", err, body)
			}
			if body, err := os.ReadFile(seen); err != nil || !strings.Contains(string(body), "b/work.txt") || !strings.HasSuffix(string(body), base+"\n") {
				t.Errorf("err = %v, the scanner got\n%s\nwant the change and the base %s", err, body, base)
			}
		})
	}
}

func TestAScannerThatIsNotInstalledOnTheRunnerHoldsThePush(t *testing.T) {
	control, remote := pushStep(t)
	scripts := filepath.Join(control, "scripts")
	writePrograms(t, scripts, "exit 0", "team-scan")
	t.Setenv("PATH", scripts+string(os.PathListSeparator)+os.Getenv("PATH"))
	setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "team-scan" })
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if said := lastLine(stderr); !strings.Contains(said, "does not pass the scanner (exit status 127)") {
		t.Errorf("the last line is %q, want a scanner that is not found", said)
	}
}

func TestTheChecksFindTheScriptsOfTheFactory(t *testing.T) {
	control, remote := pushStep(t)
	changeBase(t, remote, "main", "state.txt", "safe\n", ".tsune/checks.yaml", "checks:\n  - name: state\n    command: check-state.sh repository\n",
		".tsune/verify/state/SKILL.md", strings.NewReplacer("COMMIT", runGitCLI(t, remote, "rev-parse", "main"), "grep -qx safe state.txt", "check-state.sh formal").Replace(stateFormal))
	runGitCLI(t, ".", "fetch", "--quiet", remote, "refs/heads/main:refs/remotes/origin/main")
	runGitCLI(t, ".", "switch", "--quiet", "--no-track", "-C", "tsune/j_1", "refs/remotes/origin/main")
	commitWork(t, ".", "safe")
	scripts := filepath.Join(control, "scripts")
	writePrograms(t, scripts, `echo "$1" >> "$TSUNE_DIR/ran"`, "check-state.sh")
	t.Setenv("PATH", scripts+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, command := range []string{"check", "verify"} {
		if code, stdout, stderr := tsune(t, command); code != 0 {
			t.Errorf("%s: code = %d, stdout = %s, stderr = %s", command, code, stdout, stderr)
		}
	}
	if ran := controlFile(t, control, "ran"); ran != "repository\nformal\n" {
		t.Errorf("the scripts ran as %q, want each check once, %s = %s", ran, contract.VerifyFile, controlFile(t, control, contract.VerifyFile))
	}
}
