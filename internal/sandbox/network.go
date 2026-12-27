package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Network says what a step reaches over IP. Its zero value opens nothing.
type Network struct {
	// Proxy is the port of the egress proxy on this machine.
	Proxy uint16
	// Open are ports of this machine that a step reaches although another program listens there.
	Open []uint16
	// Closed are ports of this machine that Open cannot name. On macOS, a step can neither connect nor listen
	// there. On Linux, a step has ports of its own.
	Closed []uint16

	// localhost opens each port of this machine that is not in busy or Closed.
	localhost bool
	busy      portsInUse
}

// lowestOpenPort is the first port that a program without capabilities opens in a new network on Linux.
const lowestOpenPort = 1024

func (n Network) check(ownNetwork bool) error {
	for _, port := range n.Open {
		if slices.Contains(n.Closed, port) {
			return fmt.Errorf("sandbox.reach: port %d of this machine is closed to every step, because a control plane can use it. Give the service another port", port)
		}
		if ownNetwork && port < lowestOpenPort {
			return fmt.Errorf("sandbox.reach: a step on Linux cannot reach port %d of this machine, because that port is below %d. Let the service listen on a port from %d", port, lowestOpenPort, lowestOpenPort)
		}
	}
	if slices.Contains(n.Closed, n.Proxy) {
		return fmt.Errorf("the egress proxy got the port %d of the control plane. Start the runner again", n.Proxy)
	}
	return nil
}

// ports are those that a step in a network of its own needs.
func (n Network) ports() []uint16 {
	ports := slices.Clone(n.Open)
	if n.Proxy != 0 {
		ports = append(ports, n.Proxy)
	}
	return union(ports, nil)
}

const (
	lookLimit = 10 * time.Second
	// nettop stops at about 3,000 lines, with no error.
	mostLines = 2500
)

var (
	// Other programs that list sockets give a child of a Go program an empty list and no error.
	listCommand = []string{"/usr/bin/nettop", "-n", "-x", "-L", "1", "-J", "state"}

	errTooManyPorts = errors.New("sandbox: the step did not start, because this machine has too many connections. The list that says which ports of this machine are in use can lack some of them. A program that an earlier step left behind can be the cause. Find the program with many connections, stop it, and run the job again")
)

var listSockets = func(ctx context.Context) *exec.Cmd {
	list := exec.CommandContext(ctx, listCommand[0], listCommand[1:]...)
	list.Env = []string{}
	return list
}

type portsInUse struct{ tcp, udp []uint16 }

// besideServices opens this machine to a step, without the ports that other programs use now. One look can
// lack a port, so it closes what either of two looks shows.
func (n Network) besideServices(ctx context.Context) (Network, error) {
	failed := false
	for looks := 0; looks < 2; {
		busy, err := n.look(ctx)
		switch {
		case err == nil:
			looks++
			n.busy.tcp, n.busy.udp = union(n.busy.tcp, busy.tcp), union(n.busy.udp, busy.udp)
		case ctx.Err() != nil:
			return Network{}, ctx.Err()
		case errors.Is(err, errTooManyPorts):
			return Network{}, err
		case failed:
			return Network{}, fmt.Errorf("sandbox: the step did not start, because the runner could not see which ports of this machine are in use: %w. Run the job again. If it fails again, run `%s` on this machine and look at its output", err, strings.Join(listCommand, " "))
		default:
			failed = true
		}
	}
	n.localhost = true
	return n, nil
}

func union(a, b []uint16) []uint16 {
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}

func (n Network) look(ctx context.Context) (portsInUse, error) {
	limited, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	list := listSockets(limited)
	list.WaitDelay = time.Second
	output, err := list.Output()
	if limited.Err() != nil {
		return portsInUse{}, fmt.Errorf("no answer within %s", lookLimit)
	}
	if err != nil {
		return portsInUse{}, err
	}
	return readPorts(string(output), n.Proxy)
}

var (
	// The list has at most 15 bytes of the name of a program, and any byte can be in it, also a line break.
	programLine = regexp.MustCompile(`^.{0,15}\.[0-9]+,,$`)
	socketStart = regexp.MustCompile(`^(tcp|udp|quic)[46] `)
	// "tcp4 127.0.0.1:80<->*:*,Listen," and "udp6 *.5353<->*.*,,".
	socketLine = regexp.MustCompile(`^(tcp|udp|quic)[46] \S+[:.](\*|[0-9]+)<->\S+[:.](?:\*|[0-9]+),([^,]*),$`)
)

const shortestSocketLine = len("udp4 *:5<->*:*,,")

func readPorts(list string, proxy uint16) (portsInUse, error) {
	var busy portsInUse
	lines := strings.Split(list, "\n")
	if len(lines) > mostLines {
		return portsInUse{}, errTooManyPorts
	}
	for _, line := range lines {
		if len(line) < shortestSocketLine || programLine.MatchString(line) || !socketStart.MatchString(line) {
			continue
		}
		socket := socketLine.FindStringSubmatch(line)
		if socket == nil {
			return portsInUse{}, errors.New("a line of the list is not clear")
		}
		protocol, port, state := socket[1], socket[2], socket[3]
		if port == "*" || protocol == "tcp" && state != "Listen" {
			continue
		}
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return portsInUse{}, errors.New("a line of the list has no port")
		}
		if protocol == "tcp" {
			busy.tcp = append(busy.tcp, uint16(number))
		} else {
			busy.udp = append(busy.udp, uint16(number))
		}
	}
	if !slices.Contains(lines, fmt.Sprintf("tcp4 127.0.0.1:%d<->*:*,Listen,", proxy)) {
		return portsInUse{}, errors.New("the list does not have the egress proxy")
	}
	return busy, nil
}

// Over IPv6, Seatbelt can take another machine as localhost, so a step connects only over IPv4. It can still
// listen over IPv6, because a server on all addresses does that.
const freePorts = `
(allow network-outbound (remote ip4 "localhost:*"))
(allow network-bind network-inbound (local ip "localhost:*"))
`

// rules come after every other rule. Of the rules with a filter, the last one that matches wins, so the order
// here says which ports win. A rule with no filter never lifts a rule with one, wherever it stands.
func (n Network) rules() string {
	var rules strings.Builder
	add := func(action, filter, host string, ports []uint16) {
		if len(ports) == 0 {
			return
		}
		fmt.Fprintf(&rules, "\n(%s", action)
		for _, port := range ports {
			fmt.Fprintf(&rules, "\n  (%s \"%s:%d\")", filter, host, port)
		}
		if strings.HasPrefix(action, "deny") {
			rules.WriteString("\n  (with message (param \"TAG\"))")
		}
		rules.WriteString(")\n")
	}
	closePorts := func(protocol string, ports []uint16) {
		add("deny network-outbound", "remote "+protocol, "*", ports)
		add("deny network-bind network-inbound", "local "+protocol, "*", ports)
	}
	if n.localhost {
		rules.WriteString(freePorts)
		closePorts("tcp", n.busy.tcp)
		closePorts("udp", n.busy.udp)
		add("allow network-outbound", "remote tcp4", "localhost", n.Open)
	}
	closePorts("ip", n.Closed)
	if n.Proxy != 0 {
		add("allow network-outbound", "remote tcp4", "localhost", []uint16{n.Proxy})
	}
	return rules.String()
}
