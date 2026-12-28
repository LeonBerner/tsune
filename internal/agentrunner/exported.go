package agentrunner

import (
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/runner"
)

// deploy/docker/entrypoint.sh has the same table.
var keysOfAgents = []runner.Credential{
	{Name: "CLAUDE_CODE_OAUTH_TOKEN", Hosts: []string{"api.anthropic.com"}},
	{Name: "ANTHROPIC_API_KEY", Hosts: []string{"api.anthropic.com"}},
	{Name: "OPENAI_API_KEY", Hosts: []string{"api.openai.com", "chatgpt.com"}},
}

// TakesExportedKeys is false when the settings say how the agents sign in, and an empty list of
// credentials also says it.
func (s Settings) TakesExportedKeys() bool {
	return s.Credentials == nil && !s.Login.Enabled && s.Kubernetes == nil
}

// WithExportedKeys also returns the credentials that it added.
func (s Settings) WithExportedKeys(getenv func(string) string) (Settings, []runner.Credential) {
	if !s.TakesExportedKeys() {
		return s, nil
	}
	s = s.copied()
	for _, key := range keysOfAgents {
		if strings.TrimSpace(getenv(key.Name)) != "" && !slices.Contains(s.EffectiveEnv(), key.Name) {
			s.Credentials = append(s.Credentials, key)
		}
	}
	return s, s.Credentials
}
