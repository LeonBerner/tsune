package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Network says what a step reaches over IP on macOS. Its zero value opens nothing, and bubblewrap does
// not use it.
type Network struct {
	// Proxy is the port of the egress proxy on this machine.
	Proxy uint16
	// Open are ports of this machine that a step reaches although another program listens there.
	Open []uint16
	// Closed are ports of this machine where a step can neither connect nor listen.
	Closed []uint16

	// localhost opens each port of this machine that is not in busy or Closed.
	localhost bool
	busy      []uint16
}

func (n Network) check() error {
	for _, port := range n.Open {
		if slices.Contains(n.Closed, port) {
			return fmt.Errorf("sandbox.reach: port %d of this machine is closed to every step, because a control plane can use it. Give the service another port", port)
		}
	}
	if slices.Contains(n.Closed, n.Proxy) {
		return fmt.Errorf("the egress proxy got the port %d of the control plane. Start the runner again", n.Proxy)
	}
	return nil
}

const lookLimit = 10 * time.Second

// Other programs that list sockets give a child of a Go program an empty list and no error.
var listSockets = func(ctx context.Context) *exec.Cmd {
	list := exec.CommandContext(ctx, "/usr/bin/nettop", "-n", "-x", "-L", "1", "-J", "state")
	list.Env = []string{}
	return list
}

// besideServices opens this machine to a step, without the ports that other programs use now.
func (n Network) besideServices() (Network, error) {
	ctx, cancel := context.WithTimeout(context.Background(), lookLimit)
	defer cancel()
	output, err := listSockets(ctx).Output()
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", lookLimit)
	}
	if err == nil {
		n.busy, err = busyPorts(string(output), n.Proxy)
	}
	if err != nil {
		return Network{}, fmt.Errorf("sandbox: the step did not start, because the runner could not see which ports of this machine are in use (/usr/bin/nettop: %w). Run the step again, or set sandbox.enabled: false in runner.yaml", err)
	}
	n.localhost = true
	return n, nil
}

// busyPorts reads lines such as "tcp4 127.0.0.1:80<->*:*,Listen," and "udp6 *.5353<->*.*,".
func busyPorts(list string, proxy uint16) ([]uint16, error) {
	var busy []uint16
	seesProxy := false
	for line := range strings.Lines(list) {
		local, rest, isSocket := strings.Cut(strings.TrimSpace(line), "<->")
		protocol, address, named := strings.Cut(local, " ")
		if !isSocket || !named || strings.HasPrefix(protocol, "tcp") && !strings.Contains(rest, ",Listen") {
			continue
		}
		text := address[strings.LastIndexAny(address, ":.")+1:]
		if text == "*" {
			continue
		}
		port, err := strconv.ParseUint(text, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("%q has no port", line)
		}
		busy = append(busy, uint16(port))
		seesProxy = seesProxy || protocol == "tcp4" && address == fmt.Sprintf("127.0.0.1:%d", proxy)
	}
	if !seesProxy {
		return nil, errors.New("the list does not have the egress proxy")
	}
	slices.Sort(busy)
	return slices.Compact(busy), nil
}

// rules come after every other rule. Seatbelt applies the last rule that matches, so the order here says
// which ports win.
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
	closePorts := func(ports []uint16) {
		add("deny network-outbound", "remote ip", "*", ports)
		add("deny network-bind network-inbound", "local ip", "*", ports)
	}
	if n.localhost {
		rules.WriteString("\n(allow network-outbound (remote ip \"localhost:*\"))\n(allow network-bind network-inbound (local ip \"localhost:*\"))\n")
		closePorts(n.busy)
		add("allow network-outbound", "remote tcp", "localhost", n.Open)
	}
	closePorts(n.Closed)
	if n.Proxy != 0 {
		add("allow network-outbound", "remote tcp", "localhost", []uint16{n.Proxy})
	}
	return rules.String()
}
