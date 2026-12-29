package harness

import (
	"cmp"
	"context"
	"fmt"
	"sync"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func (a Agent) unpriced(spec spec) string {
	if a.Budget == nil || a.Budget.USD == nil || a.Budget.Tokens != nil && !a.DollarsMustHold || !spec.noCost {
		return ""
	}
	if _, ok := priceOf(a.Prices, a.Model); ok && a.Model != "" {
		return ""
	}
	model := a.modelNamed("")
	remedy := "Add one, or set budget.tokens."
	if a.DollarsMustHold {
		remedy = "Add one. The agent or the step comes from the repository, so budget.tokens is not enough."
	}
	return fmt.Sprintf("%s reports no cost and prices.yaml has no price for %s, so a budget in dollars cannot hold this agent. %s", contract.HarnessTitle(a.Harness), model, remedy)
}

func (a Agent) modelNamed(reported string) string {
	return firstLine(cmp.Or(reported, a.Model, "the model it leaves to "+contract.HarnessTitle(a.Harness)), 100)
}

func (a Agent) costMustBeKnown() bool {
	return a.DollarsMustHold && a.Budget != nil && a.Budget.USD != nil
}

func (a Agent) costUnknown(usage *Usage) bool {
	if usage == nil || usage.Tokens == 0 && usage.Cost == 0 {
		return true
	}
	price(usage, a.Prices, []string{usage.Model, a.Model})
	return usage.CostUnknown
}

func (a Agent) unknownCost(usage *Usage) error {
	reported := ""
	if usage != nil {
		reported = usage.Model
	}
	return fmt.Errorf("%s reported no cost for %s, and prices.yaml did not give one, so a budget in dollars cannot hold this agent. The agent or the step comes from the repository, so budget.tokens is not enough", contract.HarnessTitle(a.Harness), a.modelNamed(reported))
}

type budgetWatch struct {
	budget *runnerv1.Budget
	before contract.Spend
	prices []runnerv1.Price
	model  string
	stop   context.CancelFunc
	// needsCost says that a report with an unknown cost stops the agent.
	needsCost bool

	mu      sync.Mutex
	over    string
	unknown bool
}

func (a Agent) watchBudget(ctx context.Context, usagePath string) (context.Context, *budgetWatch) {
	ctx, stop := context.WithCancel(ctx)
	watch := &budgetWatch{budget: a.Budget, prices: a.Prices, model: a.Model, stop: stop, needsCost: a.costMustBeKnown() && specs[a.Harness].costSoFar}
	if usagePath != "" {
		earlier := readUsage(usagePath)
		watch.before = contract.Spend{Tokens: earlier.Tokens, USD: earlier.Cost}
	}
	return ctx, watch
}

func (w *budgetWatch) meter(usage Usage) {
	if w.budget.IsZero() {
		return
	}
	price(&usage, w.prices, []string{usage.Model, w.model})
	spent := w.before.Add(contract.Spend{Tokens: usage.Tokens, USD: usage.Cost})
	unit, limit, used, passed := contract.Passed(w.budget, spent)
	unknown := w.needsCost && usage.CostUnknown
	if !passed && !unknown {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.over != "" || w.unknown {
		return
	}
	if passed {
		w.over = runnerv1.FormatAmount(unit, used) + " of " + runnerv1.FormatAmount(unit, limit)
	} else {
		w.unknown = true
	}
	w.stop()
}

func (w *budgetWatch) stoppedAtUnknownCost() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.unknown
}

func (w *budgetWatch) passed() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.over
}
