package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func plantPrograms(t *testing.T, folder, started string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, program := range []string{"git", "git-lfs", "gh"} {
		if err := os.WriteFile(filepath.Join(folder, program), []byte("#!/bin/sh\necho \"$0\" >> '"+started+"'\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func checkout(t *testing.T) (code int, output string) {
	t.Helper()
	var said strings.Builder
	code = Execute(t.Context(), []string{"checkout"}, strings.NewReader(""), &said, &said, "test")
	return code, said.String()
}

func TestCheckoutStartsNoProgramFromAFolderThatAStepCanWrite(t *testing.T) {
	template := stepTemplate(t)
	for name, test := range map[string]struct {
		path   string
		filter bool
	}{
		"the folder of the job before git": {"$SCRIPTS:$PATH", false},
		"an empty entry before git":        {"$SCRIPTS::$PATH", false},
		"a relative folder before git":     {"$SCRIPTS:.git:$PATH", false},
		"an empty entry after git":         {"$SCRIPTS:$PATH:", true},
		"the current folder after git":     {"$SCRIPTS:$PATH:.", true},
	} {
		t.Run(name, func(t *testing.T) {
			directory, _ := stepRepository(t, template)
			runGitCLI(t, directory, "stash", "--quiet", "--include-untracked")
			runGitCLI(t, directory, "config", "filter.lfs.required", "true")
			if test.filter {
				if err := os.WriteFile(filepath.Join(directory, ".git", "info", "attributes"), []byte("*.txt filter=lfs\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			scripts, started := filepath.Join(os.Getenv("TSUNE_DIR"), "scripts"), filepath.Join(t.TempDir(), "started")
			for _, folder := range []string{scripts, directory, filepath.Join(directory, ".git")} {
				plantPrograms(t, folder, started)
			}
			t.Setenv("PATH", strings.NewReplacer("$SCRIPTS", scripts, "$PATH", os.Getenv("PATH")).Replace(test.path))
			code, output := checkout(t)
			if body, err := os.ReadFile(started); err == nil {
				t.Errorf("a step chose the program:\n%s", body)
			}
			if !test.filter && code != 0 {
				t.Errorf("code = %d:\n%s", code, output)
			}
		})
	}
}

func TestTheFirstCloneIsMadeByTheGitOfTheMachine(t *testing.T) {
	_, _, served := forgeStep(t, stepTemplate(t))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"repo","full_name":"owner/repo","owner":{"login":"owner"},"default_branch":"main","clone_url":"` + gittest.ForgeURL + `"}`))
	}))
	t.Cleanup(api.Close)
	t.Setenv("TSUNE_FORGE_API_URL", api.URL)
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	scripts, started := filepath.Join(os.Getenv("TSUNE_DIR"), "scripts"), filepath.Join(t.TempDir(), "started")
	plantPrograms(t, scripts, started)
	t.Setenv("PATH", scripts+string(os.PathListSeparator)+os.Getenv("PATH"))
	directory := t.TempDir()
	t.Chdir(directory)
	code, output := checkout(t)
	if body, err := os.ReadFile(started); err == nil {
		t.Errorf("a step chose the program:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(directory, "README.md")); code != 0 || err != nil || served.Authorized() == 0 {
		t.Errorf("code = %d, err = %v, want a clone from the forge:\n%s", code, err, output)
	}
}

func TestACommandNamesTheSettingsThatItLeavesOut(t *testing.T) {
	template := stepTemplate(t)
	const lfs = `git config filter.lfs.clean 'git-lfs clean -- %f'; git config filter.lfs.smudge 'git-lfs smudge -- %f'; git config filter.lfs.process 'git-lfs filter-process'; git config filter.lfs.required true`
	for name, test := range map[string]struct {
		settings string
		want     int
	}{"settings that do not count": {gittest.LeftOut, 1}, "the settings of a clone": {":", 0}, "the settings of LFS": {lfs, 0}} {
		for _, command := range []string{"push", "checkout"} {
			t.Run(name+"/"+command, func(t *testing.T) {
				directory, _ := stepRepository(t, template)
				if test.settings == lfs {
					installLFS(t)
				}
				if output, err := gittest.Shell(t, directory, "git stash -q -u\n"+test.settings); err != nil {
					t.Fatalf("%v\n%s", err, output)
				}
				if command == "checkout" {
					t.Setenv(contract.BaseSHAEnv, runGitCLI(t, directory, "rev-parse", "refs/remotes/origin/main"))
				}
				var output strings.Builder
				if code := Execute(t.Context(), []string{command}, strings.NewReader(""), &output, &output, "test"); code != 0 {
					t.Fatalf("code = %d:\n%s", code, output.String())
				}
				if lines, complete := gittest.LinesOnSettings(output.String()); len(lines) != test.want || !complete {
					t.Errorf("lines on settings = %q, want %d with each name", lines, test.want)
				}
				if strings.Contains(output.String(), gittest.Hidden) {
					t.Errorf("the output has a value:\n%s", output.String())
				}
			})
		}
	}
}

func TestPushShowsASubmoduleToTheGuardAndInThePatch(t *testing.T) {
	const submodule = ".github/workflows/shared"
	control, _ := pushWorkspace(t, "README.md", "Hello\n")
	runGitCLI(t, ".", "update-index", "--add", "--cacheinfo", "160000,"+runGitCLI(t, ".", "rev-parse", "HEAD")+","+submodule)
	runGitCLI(t, ".", "commit", "--quiet", "-m", "Add a submodule")
	code, stdout, stderr := push(t)
	if code == 0 || !strings.Contains(stdout+stderr, "changes protected path "+submodule) {
		t.Fatalf("code = %d, want the push held:\n%s%s", code, stdout, stderr)
	}
	if patch, err := os.ReadFile(filepath.Join(control, contract.PatchFile)); err != nil || !strings.Contains(string(patch), "b/"+submodule) {
		t.Errorf("err = %v, the patch does not have the submodule:\n%s", err, patch)
	}
}
