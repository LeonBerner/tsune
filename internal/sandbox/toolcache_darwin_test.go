//go:build darwin

package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEachStepGetsItsOwnToolCacheFile(t *testing.T) {
	temporary := filepath.Join(t.TempDir(), "tmp")
	if err := os.Mkdir(temporary, 0o700); err != nil {
		t.Fatal(err)
	}
	first := seatbelt.environment(temporary)["xcrun_db"]
	second := seatbelt.environment(temporary)["xcrun_db"]
	if first == "" || second == "" {
		t.Fatalf("a step has no tool cache file: first=%q second=%q", first, second)
	}
	if first == second {
		t.Errorf("two steps of one run share the tool cache file %q, so one step can plant a tool for the next", first)
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("the tool cache file is present before its step starts: %q (stat: %v)", path, err)
		}
	}
}
