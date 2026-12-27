package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func requireRefusedToken(t *testing.T, named string) {
	t.Helper()
	for _, got := range []commandRun{checkToken(t), setToken(t, strings.NewReader(newRunnerToken))} {
		requireTextError(t, got, 2)
		wantAll(t, got.stderr, named)
	}
}

func TestALoopbackAddressInItsLongFormIsThisMachine(t *testing.T) {
	writeConfigFile(t, newMachine(t), "runner.yaml", "control_plane: http://[::ffff:127.0.0.1]:7331\n")
	requireWord(t, checkToken(t), "missing")
}

func TestALinkOfThisAccountLeadsNoTokenThroughOneOfAnotherAccount(t *testing.T) {
	folder, elsewhere := newMachine(t), t.TempDir()
	writeConfigFile(t, folder, "runner.yaml", "token_file: keys/token\n")
	theirs := filepath.Join(t.TempDir(), "theirs")
	for link, target := range map[string]string{filepath.Join(folder, "keys"): theirs, theirs: elsewhere} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	mine := currentUser
	t.Cleanup(func() { currentUser = mine })
	for _, run := range []func() commandRun{
		func() commandRun { return checkToken(t) },
		func() commandRun { return setToken(t, strings.NewReader(newRunnerToken)) },
	} {
		links := 0
		currentUser = func() int {
			links++
			return mine() + links - 1
		}
		got := run()
		requireTextError(t, got, 2)
		wantAll(t, got.stderr, theirs)
	}
	if left := regularFiles(t, elsewhere); len(left) != 0 {
		t.Errorf("the command wrote %q through the link of another account", left)
	}
}

func TestATokenFileThatNoTokenCanBeInIsRefused(t *testing.T) {
	for name, prepare := range map[string]func(path string) error{
		"a folder link to nothing": func(path string) error { return os.Symlink("nothing", filepath.Dir(path)) },
		"a folder":                 func(path string) error { return os.MkdirAll(path, 0o700) },
		"a pipe": func(path string) error {
			if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return syscall.Mkfifo(path, 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := newMachine(t)
			writeConfigFile(t, folder, "runner.yaml", "token_file: keys/token\n")
			if err := prepare(filepath.Join(folder, "keys", "token")); err != nil {
				t.Fatal(err)
			}
			requireRefusedToken(t, filepath.Join(folder, "keys"))
		})
	}
}

func TestTwoCommandsDoNotWriteTheTokenAtOnce(t *testing.T) {
	path := writeConfigFile(t, newMachine(t), "state/runner.token", oldRunnerToken+"\n")
	unlock, err := lockDirectory(t.Context(), filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	wait := stateLockWait
	t.Cleanup(func() { stateLockWait = wait })
	stateLockWait = 50 * time.Millisecond

	got := setToken(t, strings.NewReader(newRunnerToken))

	requireTextError(t, got, 2)
	wantAll(t, got.stderr, errLocked.Error())
	requireToken(t, path, oldRunnerToken)
}

func TestThePathsInTheSettingsDoNotControlTheTerminal(t *testing.T) {
	writeConfigFile(t, newMachine(t), "runner.yaml", `token_file: "keys\e[2J/token"
sandbox: {enabled: true, deny: ["/nothing\e[2J\r\ntsune: saved"]}
`)
	for _, got := range []commandRun{checkToken(t), setToken(t, strings.NewReader(newRunnerToken))} {
		if got.code != 0 {
			t.Fatalf("got %+v, want exit code 0", got)
		}
		requireNoControls(t, got.stdout+got.stderr)
		if strings.Contains(got.stderr, "\ntsune: saved") {
			t.Errorf("stderr = %q, want no line that the settings wrote", got.stderr)
		}
	}
}

func TestTheFirstPartOfATokenLeavesTheOldToken(t *testing.T) {
	path := writeConfigFile(t, newMachine(t), "state/runner.token", oldRunnerToken+"\n")

	got := setToken(t, strings.NewReader(newRunnerToken[:len(newRunnerToken)-1]))

	requireTextError(t, got, 2)
	requireToken(t, path, oldRunnerToken)
}
