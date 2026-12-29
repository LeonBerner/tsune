package runner

import (
	"encoding/json"
	"fmt"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

type runSpend struct {
	budget *runnerv1.Budget
	spent  contract.Spend
	work   workShare
}

// workShare counts what the work steps of a run have together.
type workShare struct {
	*runnerv1.RepositoryWork
	spent contract.Spend
	ran   time.Duration
}

func (s *runSpend) left(step runnerv1.Step) *runnerv1.Budget {
	left := tighterBudget(step.Budget, contract.Left(s.budget, s.spent))
	if s.work.HasStep(step.Name) {
		left = tighterBudget(left, contract.Left(s.work.Budget, s.work.spent))
	}
	return left
}

func (s *runSpend) add(step runnerv1.Step, entry *runnerv1.StageResult) *runnerv1.OverBudget {
	stepSpent := contract.SpendOf(entry.Tokens, entry.Cost)
	s.spent = s.spent.Add(stepSpent)
	caps := []spendingCap{{runnerv1.ScopeStep, step.Budget, stepSpent}}
	if s.work.HasStep(step.Name) {
		s.work.spent = s.work.spent.Add(stepSpent)
		s.work.ran += time.Duration(entry.DurationMillis) * time.Millisecond
		caps = append(caps, spendingCap{runnerv1.ScopeWork, s.work.Budget, s.work.spent})
	}
	for _, each := range append(caps, spendingCap{runnerv1.ScopeJob, s.budget, s.spent}) {
		if unit, limit, used, passed := contract.Passed(each.budget, each.spent); passed {
			return &runnerv1.OverBudget{Scope: each.scope, Unit: unit, Limit: limit, Spent: used, Step: step.Name}
		}
	}
	return nil
}

type spendingCap struct {
	scope  string
	budget *runnerv1.Budget
	spent  contract.Spend
}

// timeLeft is how long a step can run. shared is the time that the work steps have together, if that is what limits
// the step.
type timeLeft struct{ time, shared time.Duration }

func (s *runSpend) timeLeft(step runnerv1.Step, ofRun time.Duration) timeLeft {
	if !s.work.HasStep(step.Name) || s.work.TimeoutMillis == 0 {
		return timeLeft{time: ofRun}
	}
	shared := time.Duration(s.work.TimeoutMillis) * time.Millisecond
	if left := shared - s.work.ran; left < ofRun {
		return timeLeft{left, shared}
	}
	return timeLeft{time: ofRun}
}

func withBudget(environment []string, budget *runnerv1.Budget) ([]string, error) {
	if budget.IsZero() {
		return environment, nil
	}
	encoded, err := json.Marshal(budget)
	if err != nil {
		return nil, err
	}
	return append(environment, contract.BudgetEnv+"="+string(encoded)), nil
}

func overBudgetError(over runnerv1.OverBudget) string {
	whose := "the step's budget"
	switch over.Scope {
	case runnerv1.ScopeWork:
		whose = "what the work steps have together in a run"
	case runnerv1.ScopeJob:
		whose = "what the job's budget had left for this run"
	}
	return fmt.Sprintf("over budget: spent %s of %s, %s", runnerv1.FormatAmount(over.Unit, over.Spent), runnerv1.FormatAmount(over.Unit, over.Limit), whose)
}

// tighterBudget is the smaller cap of a and b in each unit.
func tighterBudget(a, b *runnerv1.Budget) *runnerv1.Budget {
	if a.IsZero() {
		return b
	}
	if b.IsZero() {
		return a
	}
	tighter := &runnerv1.Budget{Tokens: a.Tokens, USD: a.USD}
	if b.Tokens != nil && (tighter.Tokens == nil || *b.Tokens < *tighter.Tokens) {
		tighter.Tokens = b.Tokens
	}
	if b.USD != nil && (tighter.USD == nil || *b.USD < *tighter.USD) {
		tighter.USD = b.USD
	}
	return tighter
}
