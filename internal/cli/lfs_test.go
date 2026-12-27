package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const asLFSEnv = "TSUNE_TEST_AS_LFS"

// lfs answers git as git-lfs does. Like git-lfs, it starts the transfer program that git's settings
// name.
func lfs(store string, arguments []string) error {
	if len(arguments) == 0 {
		return fmt.Errorf("no command")
	}
	switch arguments[0] {
	case "clean", "smudge":
		body, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		if body, err = lfsFile(store, arguments[0], body); err == nil {
			_, err = os.Stdout.Write(body)
		}
		return err
	case "filter-process":
		return lfsProcess(store)
	}
	return fmt.Errorf("unknown command %s", arguments[0])
}

func lfsFile(store, command string, body []byte) ([]byte, error) {
	const start = "version https://git-lfs.github.com/spec/v1\n"
	pointer := bytes.HasPrefix(body, []byte(start))
	if command == "clean" {
		if pointer {
			return body, nil
		}
		sum := sha256.Sum256(body)
		id := hex.EncodeToString(sum[:])
		return fmt.Appendf(nil, "%soid sha256:%s\nsize %d\n", start, id, len(body)), os.WriteFile(filepath.Join(store, id), body, 0o600)
	}
	if !pointer {
		return body, nil
	}
	setting := func(name string) string {
		value, _ := exec.Command("git", "config", "--get", name).Output()
		return strings.TrimSpace(string(value))
	}
	if agent := setting("lfs.standalonetransferagent"); agent != "" {
		if program := setting("lfs.customtransfer." + agent + ".path"); program != "" {
			if err := exec.Command(program).Run(); err != nil {
				return nil, err
			}
		}
	}
	_, id, _ := strings.Cut(string(body), "sha256:")
	id, _, _ = strings.Cut(id, "\n")
	return os.ReadFile(filepath.Join(store, id))
}

func lfsProcess(store string) error {
	read := func() (lines [][]byte, err error) {
		for {
			size := make([]byte, 4)
			if _, err := io.ReadFull(os.Stdin, size); err != nil {
				return nil, err
			}
			length, err := strconv.ParseInt(string(size), 16, 32)
			if err != nil || length == 0 {
				return lines, err
			}
			line := make([]byte, length-4)
			if _, err := io.ReadFull(os.Stdin, line); err != nil {
				return nil, err
			}
			lines = append(lines, line)
		}
	}
	write := func(lines ...string) {
		for _, line := range lines {
			fmt.Fprintf(os.Stdout, "%04x%s", len(line)+4, line)
		}
		fmt.Fprint(os.Stdout, "0000")
	}
	if _, err := read(); err != nil {
		return err
	}
	write("git-filter-server\n", "version=2\n")
	if _, err := read(); err != nil {
		return err
	}
	write("capability=clean\n", "capability=smudge\n")
	for {
		headers, err := read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		content, err := read()
		if err != nil {
			return err
		}
		command, _ := strings.CutPrefix(strings.TrimSpace(string(headers[0])), "command=")
		body, err := lfsFile(store, command, bytes.Join(content, nil))
		if err != nil {
			write("status=error\n")
			continue
		}
		write("status=success\n")
		if len(body) > 0 {
			write(string(body))
		} else {
			write()
		}
		write()
	}
}

// installLFS makes a git-lfs that finds each file of source.
func installLFS(t *testing.T) (install string) {
	t.Helper()
	folder, store := t.TempDir(), t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "git-lfs"), []byte("#!/bin/sh\n"+asLFSEnv+"='"+store+"' exec '"+executable+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	return `git config filter.lfs.clean 'git-lfs clean -- %f'; git config filter.lfs.smudge 'git-lfs smudge -- %f'; git config filter.lfs.process 'git-lfs filter-process'; git config filter.lfs.required true
`
}

func lfsStep(t *testing.T) (directory string) {
	t.Helper()
	install := installLFS(t)
	directory, origin := gittest.Repository(t)
	source := t.TempDir()
	if output, err := gittest.Shell(t, source, `git clone -q "$ORIGIN" .
`+install+`
echo '*.bin filter=lfs -text' > .gitattributes; mkdir testdata; echo first > testdata/file.bin
git add .; git commit -qm 'Add a file of LFS'; git push -q origin main
[ "$(git cat-file blob HEAD:testdata/file.bin | wc -l)" -eq 3 ]
`, "ORIGIN="+origin); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if output, err := gittest.Shell(t, directory, `git reset -q --hard; git clean -qfd
`+install+`
git fetch -q; git switch -q main; git reset -q --hard origin/main; git config remote.origin.url `+stepOrigin); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if output, err := gittest.Shell(t, source, `echo second > testdata/file.bin; git commit -qam 'Change the file of LFS'; git push -q origin main main:refs/pull/3/head`); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	for name, value := range map[string]string{
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "url." + origin + ".insteadOf", "GIT_CONFIG_VALUE_0": stepOrigin,
		"TSUNE_DIR": t.TempDir(), "TSUNE_REPO": gittest.ForgeRepository, "TSUNE_FORGE_KIND": "forgejo", "TSUNE_FORGE_TOKEN": gittest.ForgeToken,
		"TSUNE_FORGE_API_URL": "http://127.0.0.1:1", "TSUNE_REPLAY_PR": "3", contract.BaseSHAEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(directory)
	return directory
}

func TestAFileOfLFSHasItsContentAfterACommandInAStep(t *testing.T) {
	for _, arguments := range [][]string{{"checkout"}, {"holdout", "--", "cat", "testdata/file.bin"}} {
		t.Run(arguments[0], func(t *testing.T) {
			directory := lfsStep(t)
			if arguments[0] == "holdout" {
				t.Setenv(contract.BaseSHAEnv, runGitCLI(t, directory, "rev-parse", "HEAD"))
			}
			var output strings.Builder
			if code := Execute(t.Context(), arguments, strings.NewReader(""), &output, &output, "test"); code != 0 {
				t.Fatalf("code = %d, output = %s", code, output.String())
			}
			if body, err := os.ReadFile(filepath.Join(directory, "testdata", "file.bin")); err != nil || string(body) != "second\n" {
				t.Errorf("the file has %q, err = %v:\n%s", body, err, output.String())
			}
			if changed := runGitCLI(t, directory, "diff", "--name-only"); changed != "" {
				t.Errorf("git sees a change in %s", changed)
			}
		})
	}
}

func TestAFileOfLFSStartsNoProgramThatAnEarlierStepNamed(t *testing.T) {
	for _, arguments := range [][]string{{"checkout"}, {"holdout", "--", "true"}} {
		t.Run(arguments[0], func(t *testing.T) {
			directory := lfsStep(t)
			if arguments[0] == "holdout" {
				t.Setenv(contract.BaseSHAEnv, runGitCLI(t, directory, "rev-parse", "HEAD"))
			}
			program, started := gittest.Program(t)
			runGitCLI(t, directory, "config", "lfs.standalonetransferagent", "named")
			runGitCLI(t, directory, "config", "lfs.customtransfer.named.path", program)
			var output strings.Builder
			Execute(t.Context(), arguments, strings.NewReader(""), &output, &output, "test")
			if got := started(); got != "" {
				t.Errorf("git-lfs started %s", got)
			}
		})
	}
}
