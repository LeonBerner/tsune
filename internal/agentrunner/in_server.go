package agentrunner

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/egress"
	"github.com/LeonBerner/tsune/internal/runner"
)

// ServerOfRunner is what a server gives to the runner in its own process. No file holds it.
type ServerOfRunner struct {
	// URL is where only the runner protocol answers.
	URL string
	// Addresses are the host:port where people reach the server.
	Addresses []string
	Token     string
	// GitHubToken is for a run that brings no token, when GH_TOKEN is not set.
	GitHubToken string
}

// ConnectedTo makes the settings those of the runner in the process of server.
func (s Settings) ConnectedTo(server ServerOfRunner) (Settings, error) {
	named := AddressOf(s.ControlPlane)
	if s.ControlPlane != defaultControlPlane && !slices.ContainsFunc(server.Addresses, func(own string) bool { return egress.SameAddress(own, named) }) {
		return Settings{}, fmt.Errorf("control_plane is %s, and this runner takes work only from the server that starts it, at %s; remove control_plane", s.ControlPlane, strings.Join(server.Addresses, " or "))
	}
	s.ControlPlane, s.server = server.URL, server
	return s, nil
}

func (s Settings) InServer() bool { return s.server.URL != "" }

// EnvironmentOfRuns is getenv with the token for a run that brings none.
func (s Settings) EnvironmentOfRuns(getenv func(string) string) func(string) string {
	return runner.WithGitHubToken(getenv, s.server.GitHubToken)
}

// AddressOf gives the host:port of a URL, or nothing for a text that is no URL.
func AddressOf(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return ""
	}
	port := parsed.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[parsed.Scheme]
	}
	return net.JoinHostPort(strings.ToLower(parsed.Hostname()), port)
}
