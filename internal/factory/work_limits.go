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

// share gives the limits of the person's work steps to the steps of the repository. One step gets only the longest
// timeout, because the sum can be longer than a token lives.
func (w *workFiller) share(steps []runnerv1.Step) WorkLimits {
	var tokens, timeout int64
	var usd float64
	allTokens, allUSD, allTimed := true, true, true
	var longest, idle time.Duration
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
			usd = min(usd+*budget.USD, math.MaxFloat64)
		}
		allTimed = allTimed && step.TimeoutMillis > 0
		ownTimeout := time.Duration(step.TimeoutMillis) * time.Millisecond
		timeout, longest = capped(timeout, int64(ownTimeout)), max(longest, ownTimeout)
		ownIdle := time.Duration(step.IdleTimeoutMillis) * time.Millisecond
		if ownIdle == 0 {
			ownIdle = runnerv1.DefaultIdleTimeout
		}
		idle = max(idle, ownIdle)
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
	} else {
		longest = 0
	}
	for i := range steps {
		steps[i].TimeoutMillis, steps[i].IdleTimeoutMillis = longest.Milliseconds(), idle.Milliseconds()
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
