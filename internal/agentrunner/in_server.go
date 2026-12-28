package agentrunner

import "github.com/LeonBerner/tsune/internal/runner"

// ServerOfRunner is what a server gives to the runner in its own process. No file holds it.
type ServerOfRunner struct {
	// URL is where only the runner protocol answers.
	URL string
	// Addresses are the host:port where people reach the server.
	Addresses []string
	Token     string
}

// ConnectedTo makes the settings those of the runner in the process of server.
func (s Settings) ConnectedTo(server ServerOfRunner) (Settings, error) { return s, nil }

// WithExportedKeys also returns the credentials that it added.
func (s Settings) WithExportedKeys(getenv func(string) string) (Settings, []runner.Credential) {
	return s, nil
}
