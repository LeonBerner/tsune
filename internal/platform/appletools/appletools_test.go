package appletools

import (
	"slices"
	"testing"
)

func TestTheNameOfTheCacheStays(t *testing.T) {
	got := WithoutCache([]string{"xcrun_db=/run/db", "xcrun_nocache=0"})
	if !slices.Contains(got, "xcrun_db=/run/db") || got[len(got)-1] != "xcrun_nocache=1" {
		t.Errorf("environment = %q, want the name of the cache, and the switch as the last entry", got)
	}
}
