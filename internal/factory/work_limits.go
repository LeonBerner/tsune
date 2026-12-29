package factory

import (
	"math"
	"slices"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

type WorkLimits struct {
	// A nil Budget, or a nil unit of it, sets no limit.
	Budget *runnerv1.Budget
	// Zero means no limit.
	Timeout time.Duration
}

// share gives the limits of the person's work steps to the steps of the repository. Each step gets the timeout too,
// because the check of the lifetime of a token looks at one step.
func (w *workFiller) share(steps []runnerv1.Step) WorkLimits {
	var tokens, timeout int64
	var usd float64
	allTokens, allUSD, allTimed := true, true, true
	idle := time.Duration(0)
	for _, step := range w.person.Steps {
		if !slices.Contains(w.person.Work, step.Name) {
			continue
		}
		var budget runnerv1.Budget
		if step.Budget != nil {
			budget = *step.Budget
		}
		if allTokens = allTokens && budget.Tokens != nil; allTokens {
			tokens = capped(tokens, *budget.Tokens)
		}
		if allUSD = allUSD && budget.USD != nil; allUSD {
			usd += *budget.USD
		}
		allTimed = allTimed && step.TimeoutMillis > 0
		timeout = capped(timeout, int64(time.Duration(step.TimeoutMillis)*time.Millisecond))
		own := time.Duration(step.IdleTimeoutMillis) * time.Millisecond
		if own == 0 {
			own = runnerv1.DefaultIdleTimeout
		}
		idle = max(idle, own)
	}
	var limits WorkLimits
	if allTokens || allUSD {
		limits.Budget = &runnerv1.Budget{}
	}
	if allTokens {
		limits.Budget.Tokens = &tokens
	}
	if allUSD {
		limits.Budget.USD = &usd
	}
	if allTimed {
		limits.Timeout = time.Duration(timeout)
	}
	for i := range steps {
		steps[i].TimeoutMillis, steps[i].IdleTimeoutMillis = limits.Timeout.Milliseconds(), idle.Milliseconds()
	}
	return limits
}

// capped adds two limits. A sum below zero would be no limit at all.
func capped(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}
