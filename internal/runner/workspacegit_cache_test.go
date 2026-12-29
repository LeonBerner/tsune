package runner

import (
	"strings"
	"testing"
)

func TestTheWorkspaceGitKeepsTheToolCacheOff(t *testing.T) {
	env := workspaceGitEnv([]string{"xcrun_nocache=0", "GIT_CONFIG_GLOBAL=/outside"}, nil)
	value, found := lastEnvValue(env, "xcrun_nocache")
	if !found {
		t.Fatalf("the git environment does not set xcrun_nocache:\n%s", strings.Join(env, "\n"))
	}
	if value != "1" {
		t.Errorf("the last xcrun_nocache is %q, want 1, so a value from outside does not turn the cache on:\n%s", value, strings.Join(env, "\n"))
	}
}

func lastEnvValue(env []string, name string) (string, bool) {
	value, found := "", false
	for _, entry := range env {
		if key, rest, ok := strings.Cut(entry, "="); ok && key == name {
			value, found = rest, true
		}
	}
	return value, found
}
