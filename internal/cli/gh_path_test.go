package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestACommandInAStepStartsNoGitHubProgramFromTheFolderOfTheJob(t *testing.T) {
	commands := map[string]struct {
		arguments []string
		calls     string
	}{
		"the first clone": {[]string{"checkout"}, "repo clone"},
		"pr open":         {[]string{"pr", "open", "--title", "Title", "--body-file", "-"}, "pr create"},
		"merge":           {[]string{"merge", "--without-review"}, "pr view 7"},
	}
	// The folder of the job, an empty entry, the current folder, relative folders and another spelling.
	const path = "$SCRIPTS:.::../planted:../control/scripts:$SCRIPTS/../scripts:$PATH"
	for command, test := range commands {
		t.Run(command, func(t *testing.T) {
			github := fakegh.Install(t, "tsune-bot")
			_, remote := pushWorkspace(t, "work.txt", "work\n")
			work, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			stepOnBranch(t)
			root := filepath.Dir(work)
			control, started := filepath.Join(root, "control"), filepath.Join(t.TempDir(), "started")
			t.Setenv("TSUNE_DIR", control)
			t.Setenv(contract.BranchEnv, "tsune/j_1")
			t.Chdir(work)
			github.SetRemote(remote)
			if command == "merge" {
				github.SetBranchPR("tsune/j_1", 7, "OPEN", false)
			}
			folders := []string{filepath.Join(control, "scripts"), filepath.Join(root, "planted")}
			if test.arguments[0] == "checkout" {
				empty := filepath.Join(root, "empty")
				if err := os.Mkdir(empty, 0o700); err != nil {
					t.Fatal(err)
				}
				t.Chdir(empty)
			} else {
				folders = append(folders, work)
			}
			for _, folder := range folders {
				plantPrograms(t, folder, started)
			}
			t.Setenv("PATH", strings.NewReplacer("$SCRIPTS", filepath.Join(control, "scripts"), "$PATH", os.Getenv("PATH")).Replace(path))
			var output strings.Builder
			code := Execute(t.Context(), test.arguments, strings.NewReader("Body"), &output, &output, "test")
			if body, err := os.ReadFile(started); err == nil {
				t.Errorf("a step chose the program:\n%s", body)
			}
			if calls := strings.Join(github.Calls(), "\n"); !strings.Contains(calls, test.calls) {
				t.Errorf("code = %d, gh was called with %q, want %q:\n%s", code, calls, test.calls, output.String())
			}
			if _, err := os.Stat("work.txt"); test.arguments[0] == "checkout" && (code != 0 || err == nil) {
				t.Errorf("code = %d, want a clone of main:\n%s", code, output.String())
			}
		})
	}
}

func TestACommandInAStepStartsTheGitHubProgramOutsideTheRepository(t *testing.T) {
	for _, temporary := range []string{"a folder in the repository", "a relative folder"} {
		for _, command := range []string{"checkout", "pr open", "merge"} {
			t.Run(command+"/"+temporary, func(t *testing.T) {
				github := fakegh.Install(t, "tsune-bot")
				control, remote := pushWorkspace(t, "work.txt", "work\n")
				github.SetRemote(remote)
				work, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				stepOnBranch(t)
				t.Setenv(contract.BranchEnv, "tsune/j_1")
				t.Chdir(work)
				folder := "tmp"
				if err := os.Mkdir(folder, 0o700); err != nil {
					t.Fatal(err)
				}
				if temporary == "a folder in the repository" {
					folder = filepath.Join(work, folder)
				}
				t.Setenv("TMPDIR", folder)
				t.Setenv("TSUNE_DIR", control)
				arguments := []string{"pr", "open", "--title", "Title", "--body-file", "-"}
				switch command {
				case "merge":
					github.SetBranchPR("tsune/j_1", 7, "OPEN", false)
					arguments = []string{"merge", "--without-review"}
				case "checkout":
					t.Setenv("TMPDIR", filepath.Join(work, "tmp"))
					t.Chdir(t.TempDir())
					arguments = []string{"checkout"}
				}
				started, bin := filepath.Join(t.TempDir(), "started"), t.TempDir()
				program, err := exec.LookPath("gh")
				if err != nil {
					t.Fatal(err)
				}
				script := "#!/bin/sh\n{ pwd -P; ls -A; git rev-parse --absolute-git-dir 2>/dev/null; } >> '" + started + "'\nexec '" + program + "' \"$@\"\n"
				if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
				var output strings.Builder
				code := Execute(t.Context(), arguments, strings.NewReader("Body"), &output, &output, "test")
				seen, err := os.ReadFile(started)
				if err != nil {
					t.Fatalf("code = %d, gh did not start:\n%s", code, output.String())
				}
				for line := range strings.Lines(string(seen)) {
					folder := strings.TrimSpace(line)
					if !strings.HasPrefix(filepath.Base(folder), "tsune-gh-") {
						t.Errorf("gh saw %q, want only an empty folder that is in no repository", folder)
					}
					if _, err := os.Stat(folder); err == nil {
						t.Errorf("%s is still there", folder)
					}
				}
				if _, err := os.Stat(".git"); command == "checkout" && (code != 0 || err != nil) {
					t.Errorf("code = %d, err = %v, want a clone:\n%s", code, err, output.String())
				}
			})
		}
	}
}

func TestTheGitHubProgramIsNotTakenFromTheHomeOfTheRun(t *testing.T) {
	pushWorkspace(t, "work.txt", "work\n")
	stepOnBranch(t)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	home, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	writePrograms(t, filepath.Join(home, "bin"), `echo "$0" >> '`+started+`'`, "gh")
	for name, value := range map[string]string{
		"TSUNE_DIR": t.TempDir(), "HOME": home, "PATH": filepath.Join(home, "bin") + string(os.PathListSeparator) + filepath.Dir(git), "HTTPS_PROXY": "http://127.0.0.1:9",
	} {
		t.Setenv(name, value)
	}
	var output strings.Builder
	code := Execute(t.Context(), []string{"pr", "open", "--title", "Title", "--body-file", "-"}, strings.NewReader("Body"), &output, &output, "test")
	if body, err := os.ReadFile(started); err == nil {
		t.Errorf("a step chose the program:\n%s", body)
	}
	if code == 0 || !strings.Contains(output.String(), "Tsune takes no program from the home of the run") {
		t.Errorf("code = %d, output = %s, want the reason", code, output.String())
	}
}

func TestACommandInAStepStartsNoGitHubProgramFromAWriteFolder(t *testing.T) {
	for command, arguments := range map[string][]string{
		"pr open": {"pr", "open", "--title", "Title", "--body-file", "-"},
		"merge":   {"merge", "--without-review"},
	} {
		t.Run(command, func(t *testing.T) {
			github := fakegh.Install(t, "tsune-bot")
			control, remote := pushWorkspace(t, "work.txt", "work\n")
			github.SetRemote(remote)
			if command == "merge" {
				github.SetBranchPR("tsune/j_1", 7, "OPEN", false)
			}
			stepOnBranch(t)
			write, kept, started := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "started")
			writePrograms(t, write, `echo "$0" >> '`+started+`'`, "gh")
			linkIn(t, filepath.Join(write, "gh"), filepath.Join(kept, "gh"))
			for name, value := range map[string]string{
				"TSUNE_DIR": control, contract.BranchEnv: "tsune/j_1", contract.WriteFoldersEnv: write, "PATH": kept + string(os.PathListSeparator) + os.Getenv("PATH"),
			} {
				t.Setenv(name, value)
			}
			var output strings.Builder
			code := Execute(t.Context(), arguments, strings.NewReader("Body"), &output, &output, "test")
			if body, err := os.ReadFile(started); err == nil {
				t.Errorf("an earlier step chose the program:\n%s", body)
			}
			if len(github.Calls()) == 0 {
				t.Errorf("code = %d, and the gh of the person did not start:\n%s", code, output.String())
			}
		})
	}
}
