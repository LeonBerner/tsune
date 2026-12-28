package sandbox

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAStepStartsOnlyWhenTheRunnerSeesThePortsInUse(t *testing.T) {
	original := listSockets
	t.Cleanup(func() { listSockets = original })
	policy := Policy{Network: Network{Proxy: 4000}, backend: &seatbelt, launcher: SandboxExec}
	const (
		proxy   = "tcp4 127.0.0.1:4000<->*:*,Listen,\n"
		first   = "mkdir \"$0/looked\" 2>/dev/null"
		unclear = "Run the job again. If it fails again, run `/usr/bin/nettop -n -x -L 1 -J state` on this machine"
	)
	for name, test := range map[string]struct {
		script       string
		closed, free []string
		refusal      string
		cause        string
	}{
		"the list has the proxy":           {script: "printf '" + proxy + "udp6 *.*<->*.*,\n'"},
		"each look shows another port":     {script: "printf '" + proxy + "'; if " + first + "; then echo 'tcp4 *:5001<->*:*,Listen,'; else echo 'udp4 *:5002<->*:*,,'; fi", closed: []string{"5001", "5002"}},
		"the first look fails":             {script: "if " + first + "; then exit 1; fi; printf '" + proxy + "'"},
		"names that look like sockets":     {script: "printf '" + proxy + "udp4 a:b<->c.611,,\nudp6 *.5003<->*.612,,\nudp4 a<->,,\nc.613,,\n'", free: []string{"5003"}},
		"a name that looks like the proxy": {script: "printf 'tcp4 127.0.0.1:4000<->*:*,Listen,.614,,\n'", refusal: unclear},
		"a list near its limit":            {script: "printf '" + proxy + "'; for port in $(/usr/bin/seq 10001 12950); do echo \"udp4 *:$port<->*:*,,\"; done", refusal: "too many", cause: "earlier step"},
		"no program":                       {script: "exec /nowhere/list", refusal: unclear},
		"a failure after a whole list":     {script: "printf '" + proxy + "'; exit 1", refusal: unclear},
		"an empty list":                    {refusal: unclear},
		"a list without the proxy":         {script: "printf 'tcp4 127.0.0.1:4001<->*:*,Listen,\n'", refusal: unclear},
		"the proxy only as a client":       {script: "printf 'tcp4 127.0.0.1:4000<->127.0.0.1:80,Established,\n'", refusal: unclear},
		"its port at another address":      {script: "printf 'tcp6 ::1.4000<->*.*,Listen,\n'", refusal: unclear},
		"a port that is not a number":      {script: "printf '" + proxy + "tcp4 127.0.0.1:http<->*:*,Listen,\n'", refusal: unclear},
		"a port that is not in a range":    {script: "printf '" + proxy + "tcp4 127.0.0.1:70000<->*:*,Listen,\n'", refusal: unclear},
	} {
		t.Run(name, func(t *testing.T) {
			looks := t.TempDir()
			listSockets = func(ctx context.Context) *exec.Cmd {
				return exec.CommandContext(ctx, "/bin/sh", "-c", test.script, looks)
			}
			args, _, _, err := policy.WrapStep(t.Context(), []string{"/usr/bin/true"}, nil)
			if started := err == nil && len(args) > 0; started != (test.refusal == "") {
				t.Fatalf("the step starts: %v, %v, want the refusal %q", started, err, test.refusal)
			}
			if err != nil {
				for _, want := range []string{"which ports of this machine are in use", test.refusal, test.cause} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("message %q lacks %q", err, want)
					}
				}
				if strings.Contains(err.Error(), "sandbox.enabled") {
					t.Errorf("message %q tells a person to turn the sandbox off", err)
				}
			}
			for _, port := range test.closed {
				if !closes(args, port) {
					t.Errorf("port %s is in use, and the step can use it", port)
				}
			}
			for _, port := range test.free {
				if closes(args, port) {
					t.Errorf("port %s is free, and the step cannot use it", port)
				}
			}
		})
	}
}

func TestAStepRunsAProgramWithAnEqualsSignInItsPath(t *testing.T) {
	original := listSockets
	t.Cleanup(func() { listSockets = original })
	listSockets = func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/echo", "tcp4 127.0.0.1:4000<->*:*,Listen,")
	}
	root := filepath.Join(canonical(t, t.TempDir()), "a=b")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(root, "program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	sandbox := &Sandbox{backend: &seatbelt, launcher: SandboxExec, read: seatbeltSystemPaths(), network: Network{Proxy: 4000}}
	policy, environment, err := sandbox.Prepare(root, nil, []string{"PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	args, _, _, err := policy.WrapStep(t.Context(), []string{program}, nil)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(args[0], args[1:]...)
	command.Env, command.Dir = environment, root
	if output, err := command.CombinedOutput(); err != nil || string(output) != "ran\n" {
		t.Fatalf("the program did not run: %v: %s", err, output)
	}
}

func closes(args []string, port string) bool {
	return strings.Contains(strings.Join(args, " "), `"*:`+port+`"`)
}

func TestNoOpenPortOpensAClosedPort(t *testing.T) {
	listen := func() (net.Listener, uint16) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener, uint16(listener.Addr().(*net.TCPAddr).Port)
	}
	_, proxy := listen()
	sandbox, err := New(Options{Home: t.TempDir(), Network: Network{Proxy: proxy}})
	if err != nil {
		t.Fatal(err)
	}
	policy, environment, err := sandbox.Prepare(shortTempDir(t), nil, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"open": true, "open and closed": false} {
		service, port := listen()
		policy.Network.Open, policy.Network.Closed = []uint16{port}, nil
		if !want {
			policy.Network.Closed = []uint16{port}
		}
		args, _, _, err := policy.WrapStep(t.Context(), []string{"/usr/bin/nc", "-w", "1", "127.0.0.1", service.Addr().String()[len("127.0.0.1:"):]}, nil)
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(args[0], args[1:]...)
		command.Env = environment
		reached := make(chan bool, 1)
		go func() { reached <- accepted(service) }()
		_ = command.Run()
		if got := <-reached; got != want {
			t.Errorf("a step reaches a port that is %s: %v, want %v", name, got, want)
		}
	}
}

func TestTheRunnerSeesEachPortInUse(t *testing.T) {
	inUse := map[string]uint16{}
	for _, each := range []struct{ network, address string }{{"tcp4", "127.0.0.1:0"}, {"tcp6", "[::1]:0"}, {"udp4", "127.0.0.1:0"}, {"udp6", "[::1]:0"}} {
		var opened interface{ Close() error }
		var address net.Addr
		if strings.HasPrefix(each.network, "tcp") {
			listener, err := net.Listen(each.network, each.address)
			if err != nil {
				t.Fatal(err)
			}
			opened, address = listener, listener.Addr()
		} else {
			conn, err := net.ListenPacket(each.network, each.address)
			if err != nil {
				t.Fatal(err)
			}
			opened, address = conn, conn.LocalAddr()
		}
		t.Cleanup(func() { _ = opened.Close() })
		inUse[each.network] = netip.MustParseAddrPort(address.String()).Port()
	}
	policy := Policy{Network: Network{Proxy: inUse["tcp4"]}, backend: &seatbelt, launcher: SandboxExec}
	args, _, _, err := policy.WrapStep(t.Context(), []string{"/usr/bin/true"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for network, port := range inUse {
		if !closes(args, strconv.Itoa(int(port))) {
			t.Errorf("a program uses port %d over %s, and the runner does not see it", port, network)
		}
	}
}
