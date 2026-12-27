package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func withFalseBrowser(t *testing.T, does string) (folder string) {
	t.Helper()
	folder = t.TempDir()
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\nplace=$(/bin/pwd)\nfolder='"+folder+"'\n"+does+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY", "WAYLAND_DISPLAY"} {
		t.Setenv(name, "")
	}
	t.Setenv("DISPLAY", ":0")
	t.Setenv("PATH", folder+":"+os.Getenv("PATH"))
	return folder
}

func TestTheBrowserGetsNoSecretOfTheShell(t *testing.T) {
	all := []string{"HOME=/home", "PATH=/bin", "LC_ALL=C", "XMODIFIERS=@im=ibus", "TSUNE_TOKEN=x", "GH_TOKEN=x", "ANTHROPIC_API_KEY=x", "SSH_AUTH_SOCK=x", "HTTPS_PROXY=x", "XDG_SECRET=x", "PATH_TOKEN=x"}
	if got := environmentOfBrowser(all); !slices.Equal(got, all[:4]) {
		t.Errorf("the browser gets %q, want %q", got, all[:4])
	}
}

func TestWithNoBrowserThereIsAReason(t *testing.T) {
	folder := withFalseBrowser(t, "exit 3")
	t.Chdir(folder)
	for want, one := range map[string]struct{ system, name, value string }{
		"over SSH":                       {"darwin", "SSH_CONNECTION", "192.0.2.1 5 192.0.2.2 22"},
		"no display":                     {"linux", "DISPLAY", ""},
		"did not find the program open":  {"darwin", "PATH", "."},
		"xdg-open did not open the page": {"linux", "PATH", folder},
	} {
		t.Run(want, func(t *testing.T) {
			t.Setenv(one.name, one.value)
			if opening := (browserOfPerson{one.system, time.Minute}).Open(t.Context(), pullURL); opening.Opened || opening.Unsafe || !strings.Contains(opening.Reason, want) {
				t.Errorf("the opening is %+v", opening)
			}
		})
	}
}

func TestARefusedAddressStartsNoProgram(t *testing.T) {
	folder := withFalseBrowser(t, `echo > "$folder/call"`)
	if opening := newBrowser().Open(t.Context(), "file:///etc/passwd"); opening.Opened || !opening.Unsafe || opening.Reason == "" {
		t.Errorf("the opening is %+v, want a refusal", opening)
	}
	if _, err := os.Stat(filepath.Join(folder, "call")); err == nil {
		t.Error("the program gets the address")
	}
}

func TestTheInboxOpensThePullRequestInTheBrowser(t *testing.T) {
	ownTerminal(t)
	folder := withFalseBrowser(t, `echo NOISE; echo NOISE >&2
{ echo "$#|$*|$place|$$"; /usr/bin/env; } > "$folder/part"
/bin/mv "$folder/part" "$folder/call"
/bin/sleep 3
echo > "$folder/alive"`)
	t.Setenv("GH_TOKEN", secretToken)
	page := judgedJob()
	program := openProgram(t, 80, 24, "--url", httptestServer(t, newInboxPlane(page.Job).handler()), "--token", secretToken)
	program.wantText(t, "Press o to open #7 on github.com")
	input, output, errors := os.Stdin, os.Stdout, os.Stderr
	t.Cleanup(func() { os.Stdin, os.Stdout, os.Stderr = input, output, errors })
	os.Stdin, os.Stdout, os.Stderr = program.Terminal, program.Terminal, program.Terminal
	program.Type(t, "o")
	call := string(fileSoon(t, filepath.Join(folder, "call")))
	first, _, _ := strings.Cut(call, "\n")
	process := first[strings.LastIndex(first, "|")+1:]
	if want := fmt.Sprintf("1|%s|/|%s", pullURL, process); first != want || strings.Contains(call, secretToken) {
		t.Errorf("the call is\n%s\nwant %s and no token", call, want)
	}
	pid, err := strconv.Atoi(process)
	if err != nil {
		t.Fatal(err)
	}
	if session, err := unix.Getsid(pid); err != nil || session != pid {
		t.Errorf("the browser is in the session %d, %v, want one of its own", session, err)
	}
	program.quit(t)
	if shown := program.AllBytes(t); strings.Contains(shown, "NOISE") {
		t.Errorf("the browser writes on the screen:\n%q", shown)
	}
	fileSoon(t, filepath.Join(folder, "alive"))
}

func fileSoon(t *testing.T, path string) []byte {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if text, err := os.ReadFile(path); err == nil {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("there is no %s", path)
		}
	}
}
