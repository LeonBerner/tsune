package ghclient

import (
	"slices"
	"strings"
	"testing"
)

func TestTheGhStepTakesNoToolCacheFromOutside(t *testing.T) {
	t.Setenv("xcrun_db", "/outside/db")
	t.Setenv("xcrun_nocache", "0")
	env := New().InStep().inherited()
	for _, entry := range env {
		if name, _, _ := strings.Cut(entry, "="); name == "xcrun_db" && entry != "xcrun_db=" {
			t.Errorf("the gh environment names a cache from outside: %q", entry)
		}
	}
	if !slices.Contains(env, "xcrun_nocache=1") {
		t.Errorf("the gh environment does not turn the tool cache off:\n%s", strings.Join(env, "\n"))
	}
}
