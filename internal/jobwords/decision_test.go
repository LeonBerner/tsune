package jobwords

import (
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestAGateNamesWhoDecided(t *testing.T) {
	for _, test := range []struct {
		who      string
		decision tsunev1.GateDecision
		want     string
	}{
		{"bea", tsunev1.GateDecision_GATE_DECISION_APPROVED, "bea approved"},
		{"", tsunev1.GateDecision_GATE_DECISION_DENIED, "somebody denied"},
		{"bea", tsunev1.GateDecision_GATE_DECISION_TIMED_OUT, "the gate timed out"},
		{"bea", tsunev1.GateDecision(99), "bea decided"},
	} {
		if got := WhoDecided(test.who, test.decision); got != test.want {
			t.Errorf("%q and %v: %q, want %q", test.who, test.decision, got, test.want)
		}
	}
}
