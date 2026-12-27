package sandbox

import "testing"

func TestAProgramThatDoesNotBecomeAStepOpensNoPorts(t *testing.T) {
	defer func(before bool) { becomesStep = before }(becomesStep)
	becomesStep = false
	if wrapped, _, _, err := openPorts("/usr/bin/tsune", []uint16{4711}, []string{"true"}, nil); err == nil {
		t.Fatalf("the program would start itself again as %q", wrapped)
	}
}
