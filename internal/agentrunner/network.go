package agentrunner

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/LeonBerner/tsune/internal/egress"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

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
	s.ControlPlane = cmp.Or(s.ControlPlane, defaultControlPlane)
	for _, controlPlane := range append([]string{AddressOf(defaultControlPlane)}, s.controlPlaneAddresses()...) {
		_, text, err := net.SplitHostPort(controlPlane)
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
