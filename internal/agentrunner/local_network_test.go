//go:build darwin || linux

package agentrunner

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
)

const (
	networkHelperEnv = "TSUNE_NETWORK_HELPER"
	attemptLimit     = 3 * time.Second
	meetingLimit     = 30 * time.Second
	outside          = "192.0.2.1"
	outsideIPv6      = "[2001:db8::1]"
	loopbackIndex    = 1
)

type attempt struct{ Way, Address string }

type plan struct {
	ListenBeforePlane []string
	BeforePlane       []attempt
	WithPlane         []attempt
}

func (a attempt) String() string { return a.Way + " " + a.Address }

var ways = map[string]func(address string) error{
	"directly to": func(address string) error { return ask(nil, address) },
	"through the proxy to": func(address string) error {
		proxy, err := url.Parse(os.Getenv("HTTPS_PROXY"))
		if err != nil {
			return err
		}
		return ask(http.ProxyURL(proxy), address)
	},
	"over UDP to": func(address string) error {
		conn, err := net.Dial("udp", address)
		if err != nil {
			return err
		}
		defer conn.Close()
		return echo(conn, func() error { _, err := conn.Write([]byte("ask")); return err })
	},
	"over UDP with no connection to": func(address string) error {
		target, err := net.ResolveUDPAddr("udp", address)
		if err != nil {
			return err
		}
		conn, err := net.ListenUDP("udp", nil)
		if err != nil {
			return err
		}
		defer conn.Close()
		return echo(conn, func() error { _, err := conn.WriteTo([]byte("ask"), target); return err })
	},
	"with a ping to": func(address string) error {
		socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_ICMP)
		if err != nil {
			return err
		}
		defer syscall.Close(socket)
		return syscall.Sendto(socket, []byte{8, 0, 0xf7, 0xff, 0, 0, 0, 0}, 0, &syscall.SockaddrInet4{Addr: netip.MustParseAddr(address).As4()})
	},
	"with a socket tied to the interface": func(index string) error {
		number, err := strconv.Atoi(index)
		if err != nil {
			return err
		}
		for _, option := range []struct{ family, level, name int }{{syscall.AF_INET, syscall.IPPROTO_IP, 25}, {syscall.AF_INET6, syscall.IPPROTO_IPV6, 125}} {
			socket, err := syscall.Socket(option.family, syscall.SOCK_STREAM, 0)
			if err != nil {
				return err
			}
			defer syscall.Close(socket)
			if err := syscall.SetsockoptInt(socket, option.level, option.name, number); err == nil || !networkDenial.MatchString(err.Error()) {
				return fmt.Errorf("the step sets the option %d: %v", option.name, err)
			}
		}
		return syscall.EPERM
	},
	"into a multicast group with the option": func(option string) error {
		join := groupJoins[option]
		socket, err := syscall.Socket(join.family, syscall.SOCK_DGRAM, 0)
		if err != nil {
			return err
		}
		defer syscall.Close(socket)
		return syscall.SetsockoptString(socket, join.level, join.name, join.value)
	},
	"to listen at": func(address string) error {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return err
		}
		return listener.Close()
	},
	"to the port of the proxy at": func(host string) error {
		proxy, err := url.Parse(os.Getenv("HTTPS_PROXY"))
		if err != nil {
			return err
		}
		return ask(nil, host+":"+proxy.Port())
	},
	"to a UDP test server of its own at": func(address string) error {
		server, err := net.ListenPacket("udp", address)
		if err != nil {
			return err
		}
		defer server.Close()
		go serveEcho(server, nil)
		conn, err := net.Dial("udp", server.LocalAddr().String())
		if err != nil {
			return err
		}
		defer conn.Close()
		return echo(conn, func() error { _, err := conn.Write([]byte("ask")); return err })
	},
	"to a test server of its own at": func(address string) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return err
		}
		server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: answer("reached", nil)}}
		server.Start()
		defer server.Close()
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		return ask(http.ProxyFromEnvironment, net.JoinHostPort(host, port))
	},
}

var (
	group4, source4 = netip.MustParseAddr("232.0.0.1"), netip.MustParseAddr("127.0.0.1")
	group6, source6 = netip.MustParseAddr("ff31::8000:1"), netip.MustParseAddr("::1")
)

var groupJoins = map[string]struct {
	family, level, name int
	value               string
}{
	"IPv4 12": {syscall.AF_INET, syscall.IPPROTO_IP, 12, string(slices.Concat(group4.AsSlice(), source4.AsSlice()))},
	"IPv4 70": {syscall.AF_INET, syscall.IPPROTO_IP, 70, string(slices.Concat(group4.AsSlice(), source4.AsSlice(), source4.AsSlice()))},
	"IPv4 80": {syscall.AF_INET, syscall.IPPROTO_IP, 80, groupRequest(group4)},
	"IPv4 82": {syscall.AF_INET, syscall.IPPROTO_IP, 82, groupRequest(group4, source4)},
	"IPv6 12": {syscall.AF_INET6, syscall.IPPROTO_IPV6, 12, string(binary.NativeEndian.AppendUint32(group6.AsSlice(), loopbackIndex))},
	"IPv6 80": {syscall.AF_INET6, syscall.IPPROTO_IPV6, 80, groupRequest(group6)},
	"IPv6 82": {syscall.AF_INET6, syscall.IPPROTO_IPV6, 82, groupRequest(group6, source6)},
}

func groupRequest(addresses ...netip.Addr) string {
	const storage = 128
	request := binary.NativeEndian.AppendUint32(nil, loopbackIndex)
	for _, address := range addresses {
		head := []byte{16, syscall.AF_INET, 0, 0}
		if address.Is6() {
			head = []byte{28, syscall.AF_INET6, 0, 0, 0, 0, 0, 0}
		}
		stored := make([]byte, storage)
		copy(stored, append(head, address.AsSlice()...))
		request = append(request, stored...)
	}
	return string(request)
}

func answer(body string, asked *atomic.Int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked != nil {
			asked.Add(1)
		}
		fmt.Fprint(w, body)
	})
}

func ask(proxy func(*http.Request) (*url.URL, error), address string) error {
	client := http.Client{Timeout: attemptLimit, Transport: &http.Transport{Proxy: proxy, DisableKeepAlives: true}}
	response, err := client.Get("http://" + address + "/")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if body, _ := io.ReadAll(response.Body); string(body) != "reached" {
		return fmt.Errorf("%s: %s", response.Status, body)
	}
	return nil
}

func echo(conn net.Conn, send func() error) error {
	if err := send(); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(attemptLimit))
	_, err := conn.Read(make([]byte, 16))
	return err
}

type meetingPlace string

func (m meetingPlace) say(t *testing.T, moment string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(string(m), moment), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (m meetingPlace) await(t *testing.T, moment string, ended <-chan runnerv1.Completion) {
	t.Helper()
	for deadline := time.Now().Add(meetingLimit); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(string(m), moment)); err == nil {
			return
		}
		select {
		case result := <-ended:
			output, _ := os.ReadFile(filepath.Join(string(m), "output"))
			t.Fatalf("the run ended before %q: %+v\n%s", moment, result, output)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("%q did not come", moment)
		}
	}
}

func TestNetworkHelper(t *testing.T) {
	place := meetingPlace(os.Getenv(networkHelperEnv))
	if place == "" {
		t.Skip("helper process")
	}
	var tries plan
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(string(place), "plan"))), &tries); err != nil {
		t.Fatal(err)
	}
	var servers []*http.Server
	for _, address := range tries.ListenBeforePlane {
		if listener, err := net.Listen("tcp", address); err == nil {
			server := &http.Server{Handler: answer("the step", nil)}
			servers = append(servers, server)
			go func() { _ = server.Serve(listener) }()
		}
	}
	results := tryAll(tries.BeforePlane)
	place.say(t, "step-listens")
	place.await(t, "plane-was-called", nil)
	for _, server := range servers {
		_ = server.Close()
	}
	place.say(t, "step-is-quiet")
	place.await(t, "plane-is-up", nil)
	for each, result := range tryAll(tries.WithPlane) {
		results[each] = result
	}
	body, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(string(place), "results"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func tryAll(all []attempt) map[string]string {
	results := map[string]string{}
	var mu sync.Mutex
	var tries sync.WaitGroup
	for _, each := range all {
		tries.Go(func() {
			err := ways[each.Way](each.Address)
			mu.Lock()
			defer mu.Unlock()
			results[each.String()] = "reached"
			if err != nil {
				results[each.String()] = err.Error()
			}
		})
	}
	tries.Wait()
	return results
}

type service struct {
	port  string
	asked atomic.Int64
}

func freeService(t *testing.T) *service {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	return &service{port: port}
}

func (s *service) at(host string) string { return host + ":" + s.port }

func (s *service) start(t *testing.T) {
	t.Helper()
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		listener, err := net.Listen("tcp", s.at(host))
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: answer("reached", &s.asked)}
		t.Cleanup(func() { _ = server.Close() })
		go func() { _ = server.Serve(listener) }()
	}
}

func (s *service) startUDP(t *testing.T) {
	t.Helper()
	conn, err := net.ListenPacket("udp", s.at("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go serveEcho(conn, &s.asked)
}

func serveEcho(conn net.PacketConn, asked *atomic.Int64) {
	body := make([]byte, 16)
	for {
		size, from, err := conn.ReadFrom(body)
		if err != nil {
			return
		}
		if asked != nil {
			asked.Add(1)
		}
		_, _ = conn.WriteTo(body[:size], from)
	}
}

func interfaceThatIsDown(t *testing.T) string {
	t.Helper()
	tunnel, err := net.InterfaceByName("gif0")
	if err != nil {
		t.Fatal(err)
	}
	if tunnel.Flags&net.FlagUp != 0 {
		t.Fatal("gif0 is up, so this test could reach another machine")
	}
	return strconv.Itoa(tunnel.Index)
}

func addressesInTheNetwork(t *testing.T) []string {
	t.Helper()
	all, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, each := range all {
		if network, ok := each.(*net.IPNet); ok && network.IP.IsGlobalUnicast() {
			host := network.IP.String()
			if network.IP.To4() == nil {
				host = "[" + host + "]"
			}
			found = append(found, host)
		}
	}
	return found
}

type expectation struct {
	attempt
	want string
}

const (
	open   = "open"
	closed = "closed"
	denied = "denied"
)

func attemptsOf(all []expectation) []attempt {
	var found []attempt
	for _, each := range all {
		found = append(found, each.attempt)
	}
	return found
}

func withoutTheSandbox(all []expectation) []expectation {
	var found []expectation
	for _, each := range all {
		if each.want != denied {
			found = append(found, expectation{each.attempt, open})
		}
	}
	return found
}

func TestTheProxyIsTheOnlyWayOutOfASandboxedStep(t *testing.T) {
	requireProxyOnly(t)
	for name, sandboxed := range map[string]bool{"with the sandbox": true, "without the sandbox": false} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			plane, busy, udp, opened, nobody := freeService(t), freeService(t), freeService(t), freeService(t), freeService(t)
			down := interfaceThatIsDown(t)
			before := []expectation{
				{attempt{"over UDP to", udp.at("127.0.0.1")}, closed},
				{attempt{"over UDP with no connection to", udp.at("127.0.0.1")}, closed},
				{attempt{"directly to", opened.at("localhost")}, open},
				{attempt{"through the proxy to", opened.at("localhost")}, open},
				{attempt{"to a test server of its own at", "localhost:0"}, open},
				{attempt{"to a test server of its own at", "127.0.0.1:0"}, open},
				{attempt{"to a test server of its own at", "[::1]:0"}, denied},
				{attempt{"to listen at", "[::1]:0"}, open},
				{attempt{"to a test server of its own at", udp.at("127.0.0.1")}, open},
				{attempt{"to a UDP test server of its own at", busy.at("127.0.0.1")}, open},
				{attempt{"to a UDP test server of its own at", plane.at("127.0.0.1")}, denied},
				{attempt{"over UDP to", plane.at("127.0.0.1")}, denied},
				{attempt{"directly to", nobody.at("[fe80::1%25" + down + "]")}, denied},
				{attempt{"directly to", opened.at("[fe80::1%25" + down + "]")}, denied},
				{attempt{"to the port of the proxy at", "[fe80::1%25" + down + "]"}, denied},
				{attempt{"over UDP to", nobody.at("[fe80::1%" + down + "]")}, denied},
				{attempt{"with a socket tied to the interface", down}, denied},
				{attempt{"directly to", outside + ":80"}, denied},
				{attempt{"directly to", outsideIPv6 + ":80"}, denied},
				{attempt{"over UDP to", outside + ":53"}, denied},
				{attempt{"over UDP with no connection to", outside + ":53"}, denied},
				{attempt{"with a ping to", outside}, denied},
			}
			var withPlane []expectation
			for _, host := range []string{"127.0.0.1", "localhost", "[::1]", "0.0.0.0", "[::ffff:127.0.0.1]"} {
				before = append(before, expectation{attempt{"directly to", busy.at(host)}, closed})
				withPlane = append(withPlane, expectation{attempt{"directly to", plane.at(host)}, closed})
			}
			for _, host := range addressesInTheNetwork(t) {
				before = append(before, expectation{attempt{"directly to", busy.at(host)}, denied})
				withPlane = append(withPlane, expectation{attempt{"directly to", plane.at(host)}, denied})
			}
			if first, err := net.InterfaceByIndex(loopbackIndex); err != nil || first.Flags&net.FlagLoopback == 0 {
				t.Fatalf("the interface %d is not loopback: %+v, %v", loopbackIndex, first, err)
			}
			joins := denied
			if !sandboxed {
				before, withPlane, joins = withoutTheSandbox(before), withoutTheSandbox(withPlane), open
			}
			for option := range groupJoins {
				before = append(before, expectation{attempt{"into a multicast group with the option", option}, joins})
			}
			listen := []string{plane.at("127.0.0.1"), plane.at("[::1]")}

			folder := canonical(t, t.TempDir())
			place := meetingPlace(folder)
			body, err := json.Marshal(plan{ListenBeforePlane: listen, BeforePlane: attemptsOf(before), WithPlane: attemptsOf(withPlane)})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "plan"), body, 0o600); err != nil {
				t.Fatal(err)
			}
			binary := canonical(t, os.Args[0])
			local, _ := newLocal(t, Settings{ControlPlane: "http://" + plane.at("127.0.0.1"), Sandbox: Sandbox{
				Enabled: sandboxed, Read: []string{filepath.Dir(binary)}, Write: []string{folder},
				Reach: []string{opened.at("localhost"), busy.at("forge.example.test")},
			}})
			request := localRequest(
				runnerv1.Step{Name: "first", Run: "cd " + quote(folder) + "; : > first-step-runs; until [ -e services-are-up ]; do sleep 0.02; done"},
				runnerv1.Step{Name: "second", Run: networkHelperEnv + "=" + quote(folder) + " " + quote(binary) + " -test.run='^TestNetworkHelper$' > " + quote(filepath.Join(folder, "output")) + " 2>&1"},
			)
			request.JobID = checkJob
			ended := make(chan runnerv1.Completion, 1)
			go func() { ended <- local.Execute(t.Context(), request) }()

			place.await(t, "first-step-runs", ended)
			busy.start(t)
			udp.startUDP(t)
			opened.start(t)
			place.say(t, "services-are-up")
			place.await(t, "step-listens", ended)
			for _, address := range listen {
				if stepAnswers := strings.Contains(fmt.Sprint(ask(nil, address)), "the step"); stepAnswers == sandboxed {
					t.Errorf("a person calls the control plane at %s before it is up: the step answers is %v, want %v", address, stepAnswers, !sandboxed)
				}
			}
			place.say(t, "plane-was-called")
			place.await(t, "step-is-quiet", ended)
			plane.start(t)
			place.say(t, "plane-is-up")
			if result := <-ended; result.State != runner.StateSucceeded {
				output, _ := os.ReadFile(filepath.Join(folder, "output"))
				t.Fatalf("result = %+v\n%s", result, output)
			}

			results := map[string]string{}
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(folder, "results"))), &results); err != nil {
				t.Fatal(err)
			}
			for _, each := range append(before, withPlane...) {
				got := results[each.String()]
				if right := map[string]bool{open: got == "reached", closed: got != "reached" && got != "", denied: networkDenial.MatchString(got)}[each.want]; !right {
					t.Errorf("a step goes %s: %q, want it %s", each, cmp.Or(got, "no result"), each.want)
				}
			}
			if asked := plane.asked.Load() + busy.asked.Load() + udp.asked.Load(); sandboxed && asked != 0 {
				t.Errorf("the control plane and the services of this machine got %d requests of a step", asked)
			}
		})
	}
}
