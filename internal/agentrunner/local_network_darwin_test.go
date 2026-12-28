package agentrunner

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"syscall"
	"testing"
)

const loopbackIndex = 1

var waysOfThisSystem = map[string]func(address string) error{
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

func onlyOnThisSystem(t *testing.T, sandboxed bool, plane, opened *service) []expectation {
	t.Helper()
	down, nobody := interfaceThatIsDown(t), freeService(t)
	if first, err := net.InterfaceByIndex(loopbackIndex); err != nil || first.Flags&net.FlagLoopback == 0 {
		t.Fatalf("the interface %d is not loopback: %+v, %v", loopbackIndex, first, err)
	}
	rows := []expectation{
		{attempt{"to a test server of its own at", "[::1]:0"}, denied},
		{attempt{"to a UDP test server of its own at", plane.at("127.0.0.1")}, denied},
		{attempt{"over UDP to", plane.at("127.0.0.1")}, denied},
		{attempt{"directly to", nobody.at("[fe80::1%25" + down + "]")}, denied},
		{attempt{"directly to", opened.at("[fe80::1%25" + down + "]")}, denied},
		{attempt{"to the port of the proxy at", "[fe80::1%25" + down + "]"}, denied},
		{attempt{"over UDP to", nobody.at("[fe80::1%" + down + "]")}, denied},
		{attempt{"with a socket tied to the interface", down}, denied},
		{attempt{"with a ping to", outside}, denied},
	}
	joins := denied
	if !sandboxed {
		rows, joins = withoutTheSandbox(rows), open
	}
	for option := range groupJoins {
		rows = append(rows, expectation{attempt{"into a multicast group with the option", option}, joins})
	}
	return rows
}
