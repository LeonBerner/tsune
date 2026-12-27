package runner

import (
	"slices"
	"strings"
	"testing"
)

func TestTheWorkspaceGitTakesNoToolCacheFromOutside(t *testing.T) {
	env := workspaceGitEnv([]string{"xcrun_db=/outside/db", "xcrun_nocache=0", "GIT_CONFIG_GLOBAL=/outside"})
	for _, entry := range env {
		if name, _, _ := strings.Cut(entry, "="); name == "xcrun_db" && entry != "xcrun_db=" {
			t.Errorf("the git environment names a cache from outside: %q", entry)
		}
	}
	if !slices.Contains(env, "xcrun_nocache=1") {
		t.Errorf("the git environment does not turn the tool cache off:\n%s", strings.Join(env, "\n"))
	}
}
