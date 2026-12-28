//go:build darwin || linux

package agentrunner

import (
	"io"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/kuberunner"
	"github.com/LeonBerner/tsune/internal/runner"
)

func TestTheRunnerInAServerTakesWorkOnlyFromThatServer(t *testing.T) {
	server := ServerOfRunner{URL: "http://127.0.0.1:50123", Addresses: []string{"127.0.0.1:8080", "tsune.example.com:443"}, Token: "secret"}
	for controlPlane, takes := range map[string]bool{
		defaultControlPlane:              true,
		"http://localhost:8080":          true,
		"https://tsune.example.com":      true,
		"http://127.0.0.1:8081":          false,
		"https://tsune.example.com:8443": false,
		"https://other.example.com":      false,
	} {
		t.Run(controlPlane, func(t *testing.T) {
			settings, err := Settings{ControlPlane: controlPlane, TokenFile: "/no/such/file"}.ConnectedTo(server)
			if !takes {
				if err == nil || !strings.Contains(err.Error(), controlPlane) {
					t.Fatalf("err = %v, want one that names %s", err, controlPlane)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if token, err := settings.Token(); settings.ControlPlane != server.URL || token != server.Token || err != nil {
				t.Errorf("it connects to %s, err = %v; want %s with the token in memory", settings.ControlPlane, err, server.URL)
			}
		})
	}
}

func TestAStepReachesNoAddressOfTheServerInItsProcess(t *testing.T) {
	requireSandbox(t)
	people, own := newNeighbour(t), newNeighbour(t)
	server := ServerOfRunner{URL: "http://" + own.address, Addresses: []string{people.address}, Token: "secret"}
	started := func(reach ...string) (*Local, Settings, error) {
		settings, err := Settings{ControlPlane: defaultControlPlane, DataDirectory: t.TempDir(), Slots: 1, Sandbox: Sandbox{Enabled: true, Reach: reach}}.ConnectedTo(server)
		if err != nil {
			return nil, settings, err
		}
		local, err := NewLocal(settings, io.Discard)
		if err == nil {
			t.Cleanup(local.Close)
		}
		return local, settings, err
	}
	local, settings, err := started()
	if err != nil {
		t.Fatal(err)
	}
	steps := proxyOf(t, local, localRequest())
	network, err := settings.network(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []*neighbour{people, own} {
		for _, target := range []string{address.address, address.byName()} {
			status, _ := steps.get(t, "http://"+target+"/")
			tunnelled, _ := steps.tunnel(t, target)
			if status != http.StatusForbidden || tunnelled != http.StatusForbidden || address.asked.Load() != 0 {
				t.Errorf("%s: %d and CONNECT %d, want both refused", target, status, tunnelled)
			}
			if _, _, err := started(target); err == nil || !strings.Contains(err.Error(), "sandbox.reach") {
				t.Errorf("sandbox.reach opens %s, err = %v", target, err)
			}
		}
		if port := netip.MustParseAddrPort(address.address).Port(); !slices.Contains(network.Closed, port) {
			t.Errorf("a step can use port %d of the server without the proxy, closed = %d", port, network.Closed)
		}
	}
}

func TestAnExportedKeyGoesOnlyToItsVendorAndGivesWayToASetting(t *testing.T) {
	claudeToken := runner.Credential{Name: "CLAUDE_CODE_OAUTH_TOKEN", Hosts: []string{"api.anthropic.com"}}
	claudeKey := runner.Credential{Name: "ANTHROPIC_API_KEY", Hosts: []string{"api.anthropic.com"}}
	openAI := runner.Credential{Name: "OPENAI_API_KEY", Hosts: []string{"api.openai.com", "chatgpt.com"}}
	every := map[string]string{"OPENAI_API_KEY": "a", "ANTHROPIC_API_KEY": "b", "CLAUDE_CODE_OAUTH_TOKEN": "c", "AWS_SECRET_ACCESS_KEY": "d", "GH_TOKEN": "e"}
	for name, test := range map[string]struct {
		settings Settings
		exported map[string]string
		want     []runner.Credential
	}{
		"each key of an agent and no other secret": {Settings{}, every, []runner.Credential{claudeToken, claudeKey, openAI}},
		"a variable with no value":                 {Settings{}, map[string]string{"ANTHROPIC_API_KEY": " \n", "OPENAI_API_KEY": ""}, nil},
		"a key that env gives to each step":        {Settings{Env: []string{"OPENAI_API_KEY"}}, every, []runner.Credential{claudeToken, claudeKey}},
		"a file that names its own":                {Settings{Credentials: []runner.Credential{openAI}}, every, nil},
		"a file that wants none":                   {Settings{Credentials: []runner.Credential{}}, every, nil},
		"the logins of this machine":               {Settings{Login: Login{Enabled: true}}, every, nil},
		"steps in Kubernetes":                      {Settings{Kubernetes: &kuberunner.Settings{}}, every, nil},
	} {
		t.Run(name, func(t *testing.T) {
			settings, added := test.settings.WithExportedKeys(func(name string) string { return test.exported[name] })
			if len(added)+len(test.want) != 0 && !reflect.DeepEqual(added, test.want) {
				t.Errorf("added %+v, want %+v", added, test.want)
			}
			if len(settings.Credentials) != len(test.settings.Credentials)+len(added) {
				t.Errorf("the runner has %+v, want what it had and what start names", settings.Credentials)
			}
		})
	}
}
