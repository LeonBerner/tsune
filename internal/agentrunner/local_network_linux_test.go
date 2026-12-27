package agentrunner

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
	"golang.org/x/sys/unix"
)

var waysOfThisSystem = map[string]func(address string) error{
	"to the abstract socket": func(name string) error {
		client := http.Client{Timeout: attemptLimit, Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", name)
			},
		}}
		response, err := client.Get("http://socket/")
		if err != nil {
			return err
		}
		return response.Body.Close()
	},
}

func onlyOnThisSystem(t *testing.T, sandboxed bool, plane, _ *service) []expectation {
	t.Helper()
	name := "@tsune-test-" + strconv.Itoa(os.Getpid()) + "-" + plane.port
	listener, err := net.Listen("unix", name)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: answer("reached", nil)}
	t.Cleanup(func() { _ = server.Close() })
	go func() { _ = server.Serve(listener) }()
	rows := []expectation{
		{attempt{"to a test server of its own at", "[::1]:0"}, open},
		{attempt{"to the abstract socket", name}, closed},
	}
	if !sandboxed {
		return withoutTheSandbox(rows)
	}
	return rows
}

func TestReachRefusesAPortOfThisMachineThatNoStepCanOpen(t *testing.T) {
	requireSandbox(t)
	for entry, refused := range map[string]bool{
		"localhost:80": true, "127.0.0.1:1023": true, "[::1]:443": true,
		"localhost:1024": false, "forge.home:80": false, "192.0.2.7:443": false,
	} {
		local, err := NewLocal(Settings{ControlPlane: "http://192.0.2.5:4711", DataDirectory: t.TempDir(), Slots: 1, Sandbox: Sandbox{Enabled: true, Reach: []string{entry}}}, io.Discard)
		if err == nil {
			local.Close()
		}
		if !refused {
			if err != nil {
				t.Errorf("sandbox.reach with %s: the runner did not start: %v", entry, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("sandbox.reach with %s: the runner started, want an error", entry)
			continue
		}
		_, port, _ := net.SplitHostPort(entry)
		for _, want := range []string{"sandbox.reach", port, "1024"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("sandbox.reach with %s: the message %q lacks %q", entry, err, want)
			}
		}
	}
}

const bubblewrapInBetweenRole = "bwrap"

func init() {
	if os.Getenv("TSUNE_TEST_ROLE") == bubblewrapInBetweenRole {
		_ = os.Unsetenv("TSUNE_TEST_ROLE")
		os.Exit(bubblewrapInBetween(os.Args[1], os.Args[2], os.Args[3:]))
	}
}

const (
	handOverWorks      = ""
	handOverLost       = "lost"
	handOverUnanswered = "unanswered"
	unansweredFor      = 3 * time.Second
)

type handOver string

func (h handOver) becomes(t *testing.T, mode string) {
	t.Helper()
	for name, body := range map[string]string{"mode": mode, "sockets": ""} {
		if err := os.WriteFile(filepath.Join(string(h), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (h handOver) sockets() string {
	return readFileOrEmpty(filepath.Join(string(h), "sockets"))
}

func newHandOver(t *testing.T) handOver {
	t.Helper()
	requireSandbox(t)
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Fatal(err)
	}
	folder, bin := t.TempDir(), t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nTSUNE_TEST_ROLE=%s exec %s %s %s \"$@\"\n", bubblewrapInBetweenRole, quote(canonical(t, os.Args[0])), quote(folder), quote(bwrap))
	if err := os.WriteFile(filepath.Join(bin, "bwrap"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return handOver(folder)
}

func bubblewrapInBetween(folder, bwrap string, args []string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "the test between the runner and bwrap:", err)
		return 1
	}
	mode, err := os.ReadFile(filepath.Join(folder, "mode"))
	if err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	if string(mode) == handOverWorks {
		return fail(syscall.Exec(bwrap, append([]string{bwrap}, args...), os.Environ()))
	}
	command := exec.Command(bwrap, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	var silent []int
	for file := 3; file < 16; file++ {
		syscall.CloseOnExec(file)
		command.ExtraFiles = append(command.ExtraFiles, nil)
		kind, err := unix.GetsockoptInt(file, unix.SOL_SOCKET, unix.SO_TYPE)
		if err != nil {
			continue
		}
		if domain, err := unix.GetsockoptInt(file, unix.SOL_SOCKET, unix.SO_DOMAIN); err != nil || domain != unix.AF_UNIX {
			continue
		}
		if string(mode) == handOverUnanswered {
			pair, err := unix.Socketpair(unix.AF_UNIX, kind|unix.SOCK_CLOEXEC, 0)
			if err != nil {
				return fail(err)
			}
			command.ExtraFiles[len(command.ExtraFiles)-1] = os.NewFile(uintptr(pair[0]), "unanswered")
			silent = append(silent, pair[1])
		}
		if err := os.WriteFile(filepath.Join(folder, "sockets"), []byte("replaced"), 0o600); err != nil {
			return fail(err)
		}
	}
	if err := command.Start(); err != nil {
		return fail(err)
	}
	for _, file := range command.ExtraFiles {
		if file != nil {
			_ = file.Close()
		}
	}
	timer := time.AfterFunc(unansweredFor, func() {
		for _, file := range silent {
			_ = unix.Close(file)
		}
	})
	defer timer.Stop()
	_ = command.Wait()
	return command.ProcessState.ExitCode()
}

func TestAStepRunsOnlyAfterTheRunnerHasItsListener(t *testing.T) {
	between := newHandOver(t)
	s := newSandboxedRunner(t, Sandbox{}, "")
	for _, test := range []struct {
		name, mode string
		runs       bool
	}{
		{"the hand-over works", handOverWorks, true},
		{"the listener cannot go to the runner", handOverLost, false},
		{"the runner does not take the listener", handOverUnanswered, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			between.becomes(t, test.mode)
			ran := filepath.Join(s.output, "ran-"+test.mode)
			request := sandboxedRequest(": > " + quote(ran))
			showStepsOfAFailure(t, s.data, request.RunID)
			result := s.local.Execute(t.Context(), request)
			_, err := os.Stat(ran)
			if runs := err == nil; runs != test.runs {
				t.Errorf("the command of the step ran is %v, want %v", runs, test.runs)
			}
			want := runner.StateFailed
			if test.runs {
				want = runner.StateSucceeded
			}
			if result.State != want {
				t.Errorf("the state of the run is not %q: %+v", want, result)
			}
			if !test.runs && between.sockets() == "" {
				t.Error("the runner gave bwrap no Unix socket among the files 3 to 15, so this test did not break the hand-over")
			}
		})
	}
}

func listeners(t *testing.T) []string {
	t.Helper()
	files, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, each := range files {
		file, err := strconv.Atoi(each.Name())
		if err != nil {
			t.Fatal(err)
		}
		if listens, err := unix.GetsockoptInt(file, unix.SOL_SOCKET, unix.SO_ACCEPTCONN); err != nil || listens == 0 {
			continue
		}
		address, err := unix.Getsockname(file)
		if err != nil {
			continue
		}
		switch at := address.(type) {
		case *unix.SockaddrInet4:
			found = append(found, net.JoinHostPort(net.IP(at.Addr[:]).String(), strconv.Itoa(at.Port)))
		case *unix.SockaddrInet6:
			found = append(found, net.JoinHostPort(net.IP(at.Addr[:]).String(), strconv.Itoa(at.Port)))
		}
	}
	slices.Sort(found)
	return found
}

func TestTheRunnerHoldsTheListenersOfAStepOnlyWhileItRuns(t *testing.T) {
	opened := newNeighbour(t)
	s := newSandboxedRunner(t, Sandbox{Reach: []string{opened.address}}, "")
	place := meetingPlace(s.output)
	before := listeners(t)
	request := sandboxedRequest("cd " + quote(s.output) + "; : > step-runs; until [ -e step-may-end ]; do sleep 0.02; done")
	showStepsOfAFailure(t, s.data, request.RunID)
	ended := make(chan runnerv1.Completion, 1)
	go func() { ended <- s.local.Execute(t.Context(), request) }()
	place.await(t, "step-runs", ended)
	during := listeners(t)
	place.say(t, "step-may-end")
	if result := <-ended; result.State != runner.StateSucceeded {
		t.Fatalf("result = %+v", result)
	}
	after := listeners(t)
	for deadline := time.Now().Add(attemptLimit); !slices.Equal(after, before) && time.Now().Before(deadline); after = listeners(t) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(during) < len(before)+2 {
		t.Errorf("when the command of the step starts, the runner listens at %q, before the step at %q: want one more for the proxy and one more for sandbox.reach", during, before)
	}
	if !slices.Equal(after, before) {
		t.Errorf("after the step the runner listens at %q, before the step at %q: want the same", after, before)
	}
}

func TestTheRunnerDoesNotStartWhereAStepGetsNoNetworkOfItsOwn(t *testing.T) {
	refuse := func(t *testing.T, wants ...string) {
		t.Helper()
		local, err := NewLocal(Settings{DataDirectory: t.TempDir(), Slots: 1, Sandbox: Sandbox{Enabled: true}}, io.Discard)
		if err == nil {
			local.Close()
			t.Fatal("the runner started, want an error")
		}
		for _, want := range append(wants, "sandbox.enabled: false") {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the message %q lacks %q", err, want)
			}
		}
	}
	for name, test := range map[string]struct{ says, cause string }{
		"AppArmor has no profile for bwrap":     {"bwrap: loopback: Failed RTM_NEWADDR: Operation not permitted", "AppArmor"},
		"the machine allows no more networks":   {"bwrap: Creating new namespace failed: nesting depth or /proc/sys/user/max_*_namespaces exceeded (ENOSPC)", "user.max_net_namespaces"},
		"a container without the three options": {"bwrap: No permissions to create a new namespace", "container"},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			script := "#!/bin/sh\nfor each do [ \"$each\" != --share-net ] || exit 0; done\necho " + quote(test.says) + " >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "bwrap"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			refuse(t, test.says, test.cause)
		})
	}
	t.Run("the listener cannot go to the runner", func(t *testing.T) {
		newHandOver(t).becomes(t, handOverLost)
		refuse(t)
	})
}
