package runnerv1

import "testing"

func TestAnAmountOfDollarsNeverLooksLikeNothing(t *testing.T) {
	for amount, want := range map[float64]string{
		0: "$0.00", 1e-300: "less than $0.0001", 0.00009: "less than $0.0001", 0.0001: "$0.0001", 0.00125: "$0.00125", 0.01: "$0.01", 12.4: "$12.40", 1e300: "$1e+300",
	} {
		if got := FormatAmount(UnitUSD, amount); got != want {
			t.Errorf("%v dollars = %q, want %q", amount, got, want)
		}
	}
}

func TestARunnerReportsOnlyTheBudgetsThatItHolds(t *testing.T) {
	for scope, valid := range map[string]bool{ScopeStep: true, ScopeWork: true, ScopeJob: true, ScopeProject: false, ScopeAutomation: false, "": false} {
		if err := (OverBudget{Scope: scope, Unit: UnitUSD, Limit: 5, Spent: 5.5, Step: "implement"}).Validate(); (err == nil) != valid {
			t.Errorf("scope %q: err = %v, want valid: %t", scope, err, valid)
		}
	}
}
