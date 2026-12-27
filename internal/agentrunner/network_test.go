package agentrunner

import (
	"io"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

func TestTheNetworkOfAStepClosesThePortsOfAControlPlane(t *testing.T) {
	reach := []string{"localhost:11434", "127.0.0.2:5000", "[::1]:5001", "forge.home:3000", "192.0.2.7:80", "[fd12::7]:8080"}
	for controlPlane, port := range map[string]uint16{
		"":                                7331,
		"http://127.0.0.1:4711":           4711,
		"https://tsune.example.test":      443,
		"http://tsune.example.test:8080/": 8080,
	} {
		got, err := reachSettings(controlPlane, reach...).network(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000})
		want := sandbox.Network{Proxy: 50000, Open: []uint16{11434, 5000, 5001}, Closed: []uint16{7331, port}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("the control plane %q: %+v, %v, want %+v", controlPlane, got, err, want)
		}
	}
}

func TestReachOpensNoPortOfAControlPlaneOnThisMachine(t *testing.T) {
	if goos != "darwin" {
		t.Skip("on Linux, the sandbox closes no port yet")
	}
	for _, entry := range []string{"localhost:7331", "127.0.0.1:4711"} {
		settings := reachSettings("http://192.0.2.5:4711", entry)
		settings.DataDirectory = t.TempDir()
		local, err := NewLocal(settings, io.Discard)
		if err == nil {
			local.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "sandbox.reach") || !strings.Contains(err.Error(), "closed to every step") {
			t.Errorf("%s: %v, want an error that names sandbox.reach", entry, err)
		}
	}
}
