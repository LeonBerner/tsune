package sandbox

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestAStepDoesNotStartWhenTheRunnerCannotSeeThePortsInUse(t *testing.T) {
	original := listSockets
	t.Cleanup(func() { listSockets = original })
	policy := Policy{Network: Network{Proxy: 4000}, backend: &seatbelt, launcher: SandboxExec}
	const proxy = "tcp4 127.0.0.1:4000<->*:*,Listen,\n"
	for name, test := range map[string]struct {
		script  string
		started bool
	}{
		"the list has the proxy":        {"printf '" + proxy + "udp6 *.*<->*.*,\n'", true},
		"no program":                    {"exec /nowhere/list", false},
		"a failure after a whole list":  {"printf '" + proxy + "'; exit 1", false},
		"an empty list":                 {"", false},
		"a list without the proxy":      {"printf 'tcp4 127.0.0.1:4001<->*:*,Listen,\n'", false},
		"the proxy only as a client":    {"printf 'tcp4 127.0.0.1:4000<->127.0.0.1:80,Established,\n'", false},
		"its port at another address":   {"printf 'tcp6 ::1.4000<->*.*,Listen,\n'", false},
		"a port that is not a number":   {"printf '" + proxy + "tcp4 127.0.0.1:http<->*:*,Listen,\n'", false},
		"a port that is not in a range": {"printf '" + proxy + "tcp4 127.0.0.1:70000<->*:*,Listen,\n'", false},
	} {
		t.Run(name, func(t *testing.T) {
			listSockets = func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, "/bin/sh", "-c", test.script) }
			args, err := policy.WrapStep([]string{"/usr/bin/true"})
			if started := err == nil && len(args) > 0; started != test.started {
				t.Fatalf("WrapStep = %q, %v, want the step to start: %v", args, err, test.started)
			}
			if err != nil && !strings.Contains(err.Error(), "which ports of this machine are in use") {
				t.Errorf("message %q lacks the reason", err)
			}
		})
	}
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
	service, port := listen()
	sandbox, err := New(Options{Home: t.TempDir(), Network: Network{Proxy: proxy, Open: []uint16{port}}})
	if err != nil {
		t.Fatal(err)
	}
	policy, environment, err := sandbox.Prepare(shortTempDir(t), nil, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		closed []uint16
		want   bool
	}{"open": {nil, true}, "open and closed": {[]uint16{port}, false}} {
		policy.Network.Closed = test.closed
		args, err := policy.WrapStep([]string{"/usr/bin/nc", "-w", "1", "127.0.0.1", service.Addr().String()[len("127.0.0.1:"):]})
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(args[0], args[1:]...)
		command.Env = environment
		reached := make(chan bool, 1)
		go func() { reached <- accepted(service) }()
		_ = command.Run()
		if got := <-reached; got != test.want {
			t.Errorf("a step reaches a port that is %s: %v, want %v", name, got, test.want)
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
	seen, err := Network{Proxy: inUse["tcp4"]}.besideServices()
	if err != nil {
		t.Fatal(err)
	}
	for network, port := range inUse {
		if !slices.Contains(seen.busy, port) {
			t.Errorf("a program uses port %d over %s, and the runner does not see it", port, network)
		}
	}
}
