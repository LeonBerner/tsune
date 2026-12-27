package cli

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/runnerconfig"
)

const (
	oldRunnerToken = "mch_01d5e1f901d5e1f901d5e1f901d5e1f901d5e1f901d5e1f901d5e1f901d5e1f9"
	newRunnerToken = "mch_ae377ab3ae377ab3ae377ab3ae377ab3ae377ab3ae377ab3ae377ab3ae377ab3"
)

func setToken(t *testing.T, stdin io.Reader, flags ...string) commandRun {
	t.Helper()
	got := runWithInput(t, stdin, append([]string{"runner", "set-token"}, flags...)...)
	for _, token := range []string{oldRunnerToken, newRunnerToken} {
		if strings.Contains(got.stdout+got.stderr, token) {
			t.Errorf("the command shows the token: %+v", got)
		}
	}
	if strings.Contains(got.stderr, "unknown ") && !strings.Contains(got.stderr, "unknown key") {
		t.Errorf("got %+v, want a command that exists", got)
	}
	return got
}

func checkToken(t *testing.T, flags ...string) commandRun {
	t.Helper()
	return setToken(t, unreadInput{t}, append([]string{"--check"}, flags...)...)
}

func requireWord(t *testing.T, got commandRun, want string) {
	t.Helper()
	if got.code != 0 || got.stdout != want+"\n" {
		t.Errorf("got %+v, want exit code 0 and only the word %q on stdout", got, want)
	}
}

func requireToken(t *testing.T, path, want string) {
	t.Helper()
	if body, err := os.ReadFile(path); err != nil || string(body) != want+"\n" {
		t.Errorf("%s holds %q, err = %v; want %q and one line end", path, body, err, want)
	}
}

func TestANewTokenGoesWhereEachFormOfThePathLeads(t *testing.T) {
	for written, place := range map[string]string{
		"token_file: ~/keys/token":                               "keys/token",
		"token_file: \"~/my keys/token\"  # of the runner":       "my keys/token",
		"token_file: '~/my keys/token'":                          "my keys/token",
		"token_file: my keys/token":                              ".tsune/my keys/token",
		"token_file: \"my keys/token\"":                          ".tsune/my keys/token",
		"token_file:\tkeys/#1 # of the runner":                   ".tsune/keys/#1",
		"token_file: ~keys/token\r":                              ".tsune/~keys/token",
		"token_file:":                                            ".tsune/state/runner.token",
		"token_file: \"\"\nslots: 2":                             ".tsune/state/runner.token",
		"# token_file: keys/token\nslots: 2 # and no token_file": ".tsune/state/runner.token",
		"token_file: \"keys\\ttoken\"":                           ".tsune/keys\ttoken",
		"token_file: 'it''s/token'":                              ".tsune/it's/token",
		"token_file: \"keys #1/token\"":                          ".tsune/keys #1/token",
		"token_file: &key keys/token":                            ".tsune/keys/token",
		"token_file: >-\n  keys/token":                           ".tsune/keys/token",
		"token_file: keys/token\n\n  of the runner":              ".tsune/keys/token\nof the runner",
		"token_file:\n  keys/token":                              ".tsune/keys/token",
		"token_file: ~":                                          ".tsune/state/runner.token",
		"token_file: null":                                       ".tsune/state/runner.token",
		"{slots: 2, token_file: keys/token}":                     ".tsune/keys/token",
		"\"token_file\": keys/token":                             ".tsune/keys/token",
		"? token_file\n: keys/token":                             ".tsune/keys/token",
		"\"token\\u005ffile\": keys/token":                       ".tsune/keys/token",
		"token_file: keys\u00a0/token\u00a0":                     ".tsune/keys\u00a0/token\u00a0",
		"token_file: ../keys/token":                              "keys/token",
		"control_plane: http://10.0.0.5:7331\ntoken_file: a/b/c": ".tsune/a/b/c",
		"credentials: [{name: A_KEY, hosts: [a.test], file: k}]": ".tsune/state/runner.token",
	} {
		t.Run(written, func(t *testing.T) {
			folder := newMachine(t)
			settings := writeConfigFile(t, folder, "runner.yaml", written+"\n")
			path := filepath.Join(filepath.Dir(folder), place)

			got := setToken(t, strings.NewReader(newRunnerToken+"\n"))

			if got.code != 0 {
				t.Fatalf("got %+v, want exit code 0", got)
			}
			requireToken(t, path, newRunnerToken)
			if mode := modeOf(t, path); mode != 0o600 {
				t.Errorf("the file has mode %o, want 600", mode)
			}
			if mode := modeOf(t, filepath.Dir(path)); mode&0o077 != 0 && filepath.Dir(path) != filepath.Dir(folder) {
				t.Errorf("the folder of the file has mode %o, want it closed to other users", mode)
			}
			loaded, err := runnerconfig.Load(settings)
			if err != nil {
				t.Fatal(err)
			}
			if token, err := loaded.Token(); err != nil || token != newRunnerToken {
				t.Errorf("the runner reads %q, err = %v; want the new token", token, err)
			}
		})
	}
}

func TestTheFirstTokenOfAMachineMakesTheFolderAndHidesItFromGit(t *testing.T) {
	folder := newMachine(t)

	if got := setToken(t, strings.NewReader(newRunnerToken)); got.code != 0 {
		t.Fatalf("got %+v, want exit code 0", got)
	}

	requireToken(t, filepath.Join(folder, "state", "runner.token"), newRunnerToken)
	for _, path := range []string{folder, filepath.Join(folder, "state")} {
		if mode := modeOf(t, path); mode != 0o700 {
			t.Errorf("%s has mode %o, want 700", path, mode)
		}
	}
	if !hidesEverything(t, filepath.Join(folder, "state", ".gitignore")) {
		t.Error("state/.gitignore does not hide the folder")
	}
	if names, want := regularFiles(t, folder), []string{"state/.gitignore", "state/runner.token"}; !slices.Equal(names, want) {
		t.Errorf("the folder holds %q, want %q", names, want)
	}
}

func TestANewTokenTakesThePlaceOfTheOldOne(t *testing.T) {
	folder := t.TempDir()
	settings := writeConfigFile(t, folder, "runner.yaml", "control_plane: https://tsune.example.com\ntoken_file: keys/token\n")
	path := writeConfigFile(t, folder, "keys/token", oldRunnerToken+"\n")

	if got := setToken(t, strings.NewReader("  "+newRunnerToken+"\r\n\n"), "--config", settings); got.code != 0 {
		t.Fatalf("got %+v, want exit code 0, also for a runner of another machine", got)
	}

	requireToken(t, path, newRunnerToken)
	if names := regularFiles(t, filepath.Dir(path)); !slices.Equal(names, []string{"token"}) {
		t.Errorf("the folder of the token holds %q, want only the token", names)
	}
}

func TestTextThatIsNoTokenLeavesTheOldToken(t *testing.T) {
	for name, given := range map[string]string{
		"nothing":            "",
		"only spaces":        " \n\t\n",
		"two tokens":         newRunnerToken + "\n" + newRunnerToken + "\n",
		"a sentence":         newRunnerToken + " is the token",
		"another secret":     "hunter2-of-ana",
		"only the first few": "mch_",
		"a long text":        newRunnerToken + strings.Repeat("a", 8<<10),
	} {
		t.Run(name, func(t *testing.T) {
			folder := newMachine(t)
			writeConfigFile(t, folder, "state/runner.token", oldRunnerToken+"\n")
			before := describeTree(t, folder)

			got := setToken(t, strings.NewReader(given))

			requireTextError(t, got, 2)
			if !strings.Contains(got.stderr, "token") || strings.Contains(got.stderr, "hunter2") {
				t.Errorf("stderr = %q, want what is wrong and not the text itself", got.stderr)
			}
			if after := describeTree(t, folder); !maps.Equal(before, after) {
				t.Errorf("the folder changed:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

func TestAFaultInTheSettingsStopsTheCheckAndTheNewToken(t *testing.T) {
	for name, body := range map[string]string{
		"an unknown key":           "token_fil: keys/token\n",
		"two keys":                 "token_file: a\ntoken_file: b\n",
		"a value of another type":  "token_file: keys/token\nslots: many\n",
		"a second document":        "token_file: keys/token\n---\nslots: 2\n",
		"no YAML":                  "token_file: [\n",
		"no URL":                   "control_plane: 10.0.0.5:7331\n",
		"a rule of the steps":      "env: [A-B]\n",
		"a key in another section": "sandbox:\n  token_file: keys/token\n",
	} {
		t.Run(name, func(t *testing.T) {
			folder := newMachine(t)
			settings := writeConfigFile(t, folder, "runner.yaml", body)
			writeConfigFile(t, folder, "state/runner.token", oldRunnerToken+"\n")
			before := describeTree(t, folder)

			for _, got := range []commandRun{checkToken(t), checkToken(t, "--config", settings), setToken(t, unreadInput{t})} {
				requireTextError(t, got, 2)
				if name != "no URL" && name != "a rule of the steps" && !strings.Contains(got.stderr, settings) {
					t.Errorf("stderr = %q, want the name of the file", got.stderr)
				}
			}
			if after := describeTree(t, folder); !maps.Equal(before, after) {
				t.Errorf("the folder changed:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

func TestTheCheckSaysInOneWordIfTheRunnerNeedsAToken(t *testing.T) {
	for address, here := range map[string]bool{
		"":                                 true,
		"http://127.0.0.1:7331":            true,
		"http://127.8.9.1:80":              true,
		"http://localhost:7331":            true,
		"http://LOCALHOST":                 true,
		"http://[::1]:7331":                true,
		"http://10.0.0.5:7331":             false,
		"http://[2001:db8::7]:7331":        false,
		"https://tsune.example.com":        false,
		"http://localhost.example.com":     false,
		"http://127.0.0.1.example.com:80":  false,
		"https://example.com/?a=127.0.0.1": false,
	} {
		t.Run(address, func(t *testing.T) {
			folder := newMachine(t)
			if address != "" {
				writeConfigFile(t, folder, "runner.yaml", "control_plane: "+address+"\ntoken_file: keys/token\n")
			}
			token := map[bool]string{true: "state/runner.token", false: "keys/token"}[address == ""]
			for _, want := range []string{"missing", "present"} {
				if want == "present" {
					writeConfigFile(t, folder, token, oldRunnerToken+"\n")
				}
				if !here {
					want = "elsewhere"
				}
				before := contents(t, filepath.Dir(folder))
				requireWord(t, checkToken(t), want)
				if after := contents(t, filepath.Dir(folder)); !maps.Equal(before, after) {
					t.Errorf("the check changed the files:\nbefore %q\nafter  %q", before, after)
				}
			}
		})
	}
}

func TestTheCheckMakesNoFolder(t *testing.T) {
	folder := newMachine(t)
	requireWord(t, checkToken(t), "missing")
	wantAbsent(t, folder)

	settings := writeConfigFile(t, t.TempDir(), "runner.yaml", "token_file: keys/token\n")
	requireWord(t, checkToken(t, "--config", settings), "missing")
	wantAbsent(t, filepath.Join(filepath.Dir(settings), "keys"))
	wantAbsent(t, filepath.Join(filepath.Dir(settings), "state"))
}

func TestTheCheckStopsAtATokenFileThatIsEmpty(t *testing.T) {
	path := writeConfigFile(t, newMachine(t), "state/runner.token", "\n")
	got := checkToken(t)
	requireTextError(t, got, 2)
	wantAll(t, got.stderr, path, "empty")
}

func TestATokenIsNeverWrittenThroughALink(t *testing.T) {
	for _, target := range []string{"a file", "nothing"} {
		t.Run("to "+target, func(t *testing.T) {
			folder, elsewhere := newMachine(t), t.TempDir()
			victim := filepath.Join(elsewhere, "victim")
			if target == "a file" {
				writeConfigFile(t, elsewhere, "victim", "")
			}
			link := filepath.Join(folder, "state", "runner.token")
			writeConfigFile(t, folder, "state/.gitignore", "*\n")
			if err := os.Symlink(victim, link); err != nil {
				t.Fatal(err)
			}
			before, outside := describeTree(t, folder), describeTree(t, elsewhere)

			for _, got := range []commandRun{checkToken(t), setToken(t, strings.NewReader(newRunnerToken))} {
				requireTextError(t, got, 2)
				wantAll(t, got.stderr, link)
			}

			if after := describeTree(t, folder); !maps.Equal(before, after) {
				t.Errorf("the folder changed:\nbefore %q\nafter  %q", before, after)
			}
			if after := describeTree(t, elsewhere); !maps.Equal(outside, after) {
				t.Errorf("the command wrote through the link:\nbefore %q\nafter  %q", outside, after)
			}
		})
	}
}

func TestATokenIsNotWrittenInAFolderThatALinkOfAnotherAccountNames(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the links of root are safe for each account")
	}
	for _, tokenFile := range []string{"keys/token", "keys/new/token"} {
		t.Run(tokenFile, func(t *testing.T) {
			folder, elsewhere := newMachine(t), t.TempDir()
			writeConfigFile(t, folder, "runner.yaml", "token_file: "+tokenFile+"\n")
			link := filepath.Join(folder, "keys")
			if err := os.Symlink(elsewhere, link); err != nil {
				t.Fatal(err)
			}
			mine := currentUser
			t.Cleanup(func() { currentUser = mine })
			currentUser = func() int { return mine() + 1 }

			for _, got := range []commandRun{checkToken(t), setToken(t, strings.NewReader(newRunnerToken))} {
				requireTextError(t, got, 2)
				wantAll(t, got.stderr, link)
			}
			if left := regularFiles(t, elsewhere); len(left) != 0 {
				t.Errorf("the command wrote %q through the link of another account", left)
			}
			wantAbsent(t, filepath.Join(elsewhere, "new"))

			currentUser = mine
			requireWord(t, checkToken(t), "missing")
			if got := setToken(t, strings.NewReader(newRunnerToken)); got.code != 0 {
				t.Errorf("got %+v, want exit code 0, because a person can keep the folder behind a link", got)
			}
			requireToken(t, filepath.Join(folder, tokenFile), newRunnerToken)
		})
	}
}

func TestAFolderThatRefusesTheNewTokenKeepsTheOldOne(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in a folder that is closed to writes")
	}
	path := writeConfigFile(t, newMachine(t), "state/runner.token", oldRunnerToken+"\n")
	writeConfigFile(t, filepath.Dir(path), ".gitignore", "*\n")
	changeMode(t, filepath.Dir(path), 0o500)
	t.Cleanup(func() { changeMode(t, filepath.Dir(path), 0o700) })

	got := setToken(t, strings.NewReader(newRunnerToken))

	requireTextError(t, got, 2)
	wantAll(t, got.stderr, filepath.Dir(path))
	requireToken(t, path, oldRunnerToken)
}

func TestTheStateFolderOfAPersonGetsNoToken(t *testing.T) {
	folder := newMachine(t)
	state := filepath.Dir(writeConfigFile(t, folder, "state/store.ts", "export {}\n"))
	before := describeTree(t, state)

	got := setToken(t, strings.NewReader(newRunnerToken))

	requireTextError(t, got, 2)
	wantAll(t, got.stderr, state, "another folder")
	if after := describeTree(t, state); !maps.Equal(before, after) {
		t.Errorf("the command changed the folder of the person:\nbefore %q\nafter  %q", before, after)
	}
}

func TestCtrlCEndsTheWaitForAToken(t *testing.T) {
	folder := newMachine(t)
	stdin := &blockedInput{asked: make(chan struct{}), closed: make(chan struct{})}
	defer close(stdin.closed)
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	ended := make(chan int, 1)
	go func() {
		ended <- Execute(ctx, []string{"runner", "set-token"}, stdin, &bytes.Buffer{}, &bytes.Buffer{}, "test")
	}()
	select {
	case <-stdin.asked:
	case code := <-ended:
		t.Fatalf("exit code = %d before the command reads stdin", code)
	}
	interrupt()
	select {
	case code := <-ended:
		if code == 0 {
			t.Error("exit code = 0, want a failure")
		}
	case <-time.After(5 * time.Second):
		t.Error("Ctrl+C does not end the command while it reads stdin")
	}
	wantAbsent(t, filepath.Join(folder, "state", "runner.token"))
}
