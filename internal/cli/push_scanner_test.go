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
		"with a folder of the home":      "$HOME/bin:$PATH",
		"with another name of the home":  "$SETTINGS/bin:$PATH",
		"with a link to the scripts":     "$LINKS/scripts:$PATH",
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := pushStep(t)
			installed, notes := t.TempDir(), t.TempDir()
			seen, started, home := filepath.Join(notes, "seen"), filepath.Join(notes, "started"), filepath.Join(notes, "home")
			settings, temporary, links := t.TempDir(), t.TempDir(), t.TempDir()
			for link, folder := range map[string]string{"home": settings, "scripts": filepath.Join(control, "scripts")} {
				if err := os.Symlink(folder, filepath.Join(links, link)); err != nil {
					t.Fatal(err)
				}
			}
			for _, folder := range []string{filepath.Join(control, "scripts"), filepath.Join(control, "other"), filepath.Join(settings, "bin")} {
				writePrograms(t, folder, `echo "$0" >> '`+started+`'`, "sh", "team-scan", "cat")
			}
			for _, folder := range []string{".", ".git"} {
				writePrograms(t, folder, `echo "$0" >> '`+started+`'`, "team-scan", "cat")
			}
			for _, folder := range []string{settings, temporary} {
				writeControlFiles(t, folder, map[string]string{"settings": "of a step"})
			}
			for name, folder := range map[string]string{"HOME": filepath.Join(links, "home"), "XDG_CONFIG_HOME": settings, "TMPDIR": temporary, "TMP": temporary, "TEMP": temporary} {
				t.Setenv(name, folder)
			}
			writePrograms(t, installed, `{ pwd -P; while cat settings; [ "$(pwd -P)" != / ]; do cd ..; done; echo "${TSUNE_BASE_REF-}"
for folder in "$TMPDIR" "$TMP" "$TEMP"; do [ "$folder" = "$HOME" ] || echo "$folder"; done; ls -A "$HOME"; cat "${XDG_CONFIG_HOME:-$HOME/.config}/settings"; } > '`+home+`'; cat > '`+seen+`'; exit 1`, "team-scan")
			t.Setenv("PATH", strings.NewReplacer("$RUN", control, "$HOME", filepath.Join(links, "home"), "$SETTINGS", settings, "$LINKS", links, "$PATH", installed+string(os.PathListSeparator)+os.Getenv("PATH")).Replace(path))
			setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "team-scan --strict" })
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if said := lastLine(stderr); !strings.Contains(said, "does not pass the scanner (exit status 1)") {
				t.Errorf("the last line is %q, want what the installed scanner says", said)
			}
			if body, err := os.ReadFile(started); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("err = %v, programs of a step ran:\n%s", err, body)
			}
			if body, err := os.ReadFile(home); err != nil || string(body) != "/\n\n" {
				t.Errorf("err = %v, the scanner found\n%s\nwant a start in /, one empty folder for the home and for temporary files, and no commit of the base", err, body)
			}
			if body, err := os.ReadFile(seen); err != nil || !strings.Contains(string(body), "b/work.txt") {
				t.Errorf("err = %v, the scanner got\n%s\nwant the change", err, body)
			}
		})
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

func TestTheScannerGetsOnlyAShortListOfVariables(t *testing.T) {
	_, remote := pushStep(t)
	installed, notes := t.TempDir(), t.TempDir()
	names := filepath.Join(notes, "names")
	writePrograms(t, installed, `env | sed 's/=.*//' | grep -vxE 'PWD|SHLVL|_|OLDPWD' | sort > '`+names+`'; exit 1`, "team-scan")
	passed := []string{
		"LANG", "LANGUAGE", "LC_ALL", "LC_CTYPE", "TZ", "TERM",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "GIT_SSL_CAINFO",
	}
	for _, name := range append(passed, "TSUNE_BASE_REF", "A_VARIABLE_OF_THE_STEP") {
		t.Setenv(name, "a value of the step")
	}
	t.Setenv("PATH", installed+string(os.PathListSeparator)+os.Getenv("PATH"))
	setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "team-scan --strict" })
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	body, err := os.ReadFile(names)
	if err != nil {
		t.Fatalf("err = %v, the scanner wrote no names", err)
	}
	has := map[string]bool{}
	for _, name := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		has[name] = true
	}
	for _, name := range append([]string{"PATH", "HOME", "XDG_CONFIG_HOME", "TMPDIR", "TMP", "TEMP"}, passed...) {
		if !has[name] {
			t.Errorf("the scanner has no %s, want it on the list", name)
		}
	}
	for name := range has {
		if !onTheScannerList(name) {
			t.Errorf("the scanner has %s, want only the names on the list", name)
		}
	}
}

func onTheScannerList(name string) bool {
	switch name {
	case "PATH", "HOME", "XDG_CONFIG_HOME", "TMPDIR", "TMP", "TEMP",
		"LANG", "LANGUAGE", "TZ", "TERM",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "GIT_SSL_CAINFO":
		return true
	}
	return strings.HasPrefix(name, "LC_")
}
