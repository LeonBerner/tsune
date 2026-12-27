package jobwords

import (
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestADecisionNamesItselfInItsQuestionAndItsResult(t *testing.T) {
	for decision, want := range map[Decision]struct{ asks, ifYes, result string }{
		Approval:     {"Approve the gate of j_1?", "goes on", "is approved"},
		Denial:       {"Deny the gate of j_1?", "ends as cancelled", "is denied"},
		SendingBack:  {"Send j_1 back?", "from step build", "is sent back to step build"},
		Merging:      {"Merge #7 of j_1?", "#7", "pull request #7"},
		AllowingPush: {"Allow the push of j_1?", "from step build", "again from step build"},
	} {
		result, _ := decision.Result("build", 7, true)
		if got := decision.Asks("j_1", 7); got != want.asks {
			t.Errorf("%s: asks %q, want %q", decision.Noun(), got, want.asks)
		}
		if got := decision.IfYes("build", 7); !strings.Contains(got, want.ifYes) {
			t.Errorf("%s: a yes does %q, want %q", decision.Noun(), got, want.ifYes)
		}
		if !strings.Contains(result, want.result) {
			t.Errorf("%s: the result is %q, want %q", decision.Noun(), result, want.result)
		}
	}
}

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
