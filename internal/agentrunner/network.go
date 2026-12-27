package agentrunner

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/LeonBerner/tsune/internal/egress"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

var _ runner.StepSandbox = sandbox.Policy{}

// network also closes the port that a control plane has by default, because one can start on this machine
// after the runner.
func (s Settings) network(proxy net.Addr) (sandbox.Network, error) {
	address, err := netip.ParseAddrPort(proxy.String())
	if err != nil {
		return sandbox.Network{}, fmt.Errorf("the address of the egress proxy: %w", err)
	}
	open, err := egress.LoopbackPorts(s.Sandbox.Reach)
	if err != nil {
		return sandbox.Network{}, fmt.Errorf("%s: %w", reachSetting, err)
	}
	var closed []uint16
	for _, controlPlane := range []string{defaultControlPlane, cmp.Or(s.ControlPlane, defaultControlPlane)} {
		_, text, err := net.SplitHostPort(Settings{ControlPlane: controlPlane}.controlPlaneAddress())
		if err != nil {
			return sandbox.Network{}, fmt.Errorf("control_plane: %w", err)
		}
		port, err := strconv.ParseUint(text, 10, 16)
		if err != nil {
			return sandbox.Network{}, fmt.Errorf("control_plane: %w", err)
		}
		closed = append(closed, uint16(port))
	}
	return sandbox.Network{Proxy: address.Port(), Open: open, Closed: closed}, nil
}
