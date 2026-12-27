package ghclient

import (
	"strings"
	"testing"
)

func TestTheGhStepKeepsTheToolCacheOff(t *testing.T) {
	t.Setenv("xcrun_nocache", "0")
	assertCacheOff(t, New().InStep().inherited())
}

func TestTheGhOutsideAStepKeepsTheToolCacheOff(t *testing.T) {
	t.Setenv("xcrun_nocache", "0")
	assertCacheOff(t, New().inherited())
}

func assertCacheOff(t *testing.T, env []string) {
	t.Helper()
	value, found := "", false
	for _, entry := range env {
		if key, rest, ok := strings.Cut(entry, "="); ok && key == "xcrun_nocache" {
			value, found = rest, true
		}
	}
	if !found {
		t.Fatalf("the gh environment does not set xcrun_nocache:\n%s", strings.Join(env, "\n"))
	}
	if value != "1" {
		t.Errorf("the last xcrun_nocache is %q, want 1, so a value from outside does not turn the cache on:\n%s", value, strings.Join(env, "\n"))
	}
}
