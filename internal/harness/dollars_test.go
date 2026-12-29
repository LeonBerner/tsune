package harness

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const localModel = "local-model-9"

func piMessage(tokens int, cost float64) string {
	return fmt.Sprintf(`{"type":"message_end","message":{"role":"assistant","usage":{"input":%d,"output":0,"cost":{"total":%v}}}}`, tokens, cost)
}

// scripted is an agent whose program prints the lines, then runs the shell command.
func scripted(t *testing.T, harness, after string, lines ...string) Agent {
	t.Helper()
	program := filepath.Join(t.TempDir(), harness)
	script := "#!/bin/sh\ncat >/dev/null\n"
	for _, line := range lines {
		script += "printf '%s\\n' '" + line + "'\n"
	}
	if err := os.WriteFile(program, []byte(script+after+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Agent{Agent: contract.Agent{Name: "implement", AgentOptions: contract.AgentOptions{Harness: harness, Model: localModel}, Program: program}}
}

func requireUnknownCostError(t *testing.T, code int, err error, harness, model string) {
	t.Helper()
	if code == 0 || err == nil {
		t.Fatalf("code = %d, err = %v, want an error", code, err)
	}
	for _, want := range []string{harness, model, "prices.yaml", "repository"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want one that names %s", err, want)
		}
	}
	if strings.Contains(strings.ToLower(err.Error()), "over budget") {
		t.Errorf("err = %v, and the agent is not over budget", err)
	}
}

func claudeResult(cost string) string {
	return `{"type":"result","subtype":"success","num_turns":1,` + cost + `"usage":{"input_tokens":1000000,"output_tokens":0}}`
}

func TestAnAgentReportsACostOfZeroOnlyWhenItIsKnown(t *testing.T) {
	priced := []runnerv1.Price{{Model: localModel, Input: 2, Output: 10}}
	for name, test := range map[string]struct {
		harness  string
		messages []string
		prices   []runnerv1.Price
		cost     float64
		unknown  bool
	}{
		"tokens at no cost and no price":                {messages: []string{piMessage(1000000, 0)}, unknown: true},
		"tokens at no cost and a price":                 {messages: []string{piMessage(1000000, 0), piMessage(1000000, 0)}, prices: priced, cost: 4},
		"tokens at no cost and a price of zero":         {messages: []string{piMessage(1000000, 0)}, prices: []runnerv1.Price{{Model: localModel}}},
		"a cost in a later message and a price":         {messages: []string{piMessage(1000000, 0), piMessage(1000000, 0.2)}, prices: priced, cost: 0.2},
		"a cost before a message at no cost, no price":  {messages: []string{piMessage(1000000, 0.2), piMessage(1000000, 0)}, cost: 0.2},
		"a message with no tokens and a cost, no price": {messages: []string{piMessage(0, 0), piMessage(1000000, 0.2)}, cost: 0.2},
		"claude, tokens and no cost":                    {harness: "claude", messages: []string{claudeMessage, claudeResult("")}, unknown: true},
		"claude, tokens at no cost and no price":        {harness: "claude", messages: []string{claudeResult(`"total_cost_usd":0,`)}, unknown: true},
		"claude, tokens at no cost and a price":         {harness: "claude", messages: []string{claudeResult(`"total_cost_usd":0,`)}, prices: priced, cost: 2},
		"claude, tokens at no cost, a price of zero":    {harness: "claude", messages: []string{claudeResult(`"total_cost_usd":0,`)}, prices: []runnerv1.Price{{Model: localModel}}},
	} {
		t.Run(name, func(t *testing.T) {
			agent := scripted(t, cmp.Or(test.harness, "pi"), "", test.messages...)
			agent.Prices, agent.Budget, agent.DollarsMustHold = test.prices, &runnerv1.Budget{USD: new(50.0)}, !test.unknown
			usagePath := filepath.Join(t.TempDir(), contract.UsageFile)
			if code, err := agent.Run(t.Context(), "system", "task", 0, io.Discard, io.Discard, usagePath, noACP); err != nil || code != 0 {
				t.Errorf("code = %d, err = %v, want the agent to work to its end", code, err)
			}
			if usage := readUsage(usagePath); math.Abs(usage.Cost-test.cost) > 1e-9 || usage.CostUnknown != test.unknown {
				t.Errorf("cost = %v, unknown %t, want %v, unknown %t", usage.Cost, usage.CostUnknown, test.cost, test.unknown)
			}
		})
	}
}

func TestAPiAgentOfARepositoryStopsAtItsFirstUnknownCost(t *testing.T) {
	wentOn := filepath.Join(t.TempDir(), "went-on")
	agent := scripted(t, "pi", "sleep 30 >/dev/null 2>&1\ntouch '"+wentOn+"'", piMessage(1000, 0))
	agent.Budget, agent.DollarsMustHold = &runnerv1.Budget{USD: new(5.0), Tokens: new(int64(1000000))}, true
	usagePath := filepath.Join(t.TempDir(), contract.UsageFile)
	var out bytes.Buffer
	code, err := agent.Run(t.Context(), "system", "task", 0, &out, io.Discard, usagePath, noACP)
	if _, statErr := os.Stat(wentOn); statErr == nil {
		t.Error("the agent worked on after it reported tokens at an unknown cost")
	}
	if usage := readUsage(usagePath); usage.Tokens != 1000 || !usage.CostUnknown {
		t.Errorf("usage = %+v, want what the agent reported, at an unknown cost", usage)
	}
	if strings.Contains(out.String(), "over budget") {
		t.Errorf("output = %q, and the agent is not over budget", out.String())
	}
	requireUnknownCostError(t, code, err, "Pi", localModel)
}

const claudeMessage = `{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":1000,"output_tokens":20},"content":[{"type":"text","text":"Done."}]}}`

func TestAnAgentThatEndsAtAnUnknownCostFailsOnlyForARepository(t *testing.T) {
	for name, test := range map[string]struct {
		harness string
		reports []string
	}{
		"claude":                          {"claude", []string{claudeMessage}},
		"claude that reports nothing":     {"claude", nil},
		"claude with a result at no cost": {"claude", []string{claudeResult(`"total_cost_usd":0,`)}},
		"acp":                             {harness: "acp"},
		"pi":                              {"pi", []string{piMessage(1000, 0)}},
	} {
		for _, ofRepository := range []bool{true, false} {
			if name == "pi" && ofRepository {
				continue
			}
			t.Run(fmt.Sprintf("%s, of a repository %t", name, ofRepository), func(t *testing.T) {
				budget := &runnerv1.Budget{USD: new(5.0), Tokens: new(int64(1000000))}
				var code int
				var err error
				title, model := contract.HarnessTitle(test.harness), localModel
				if test.harness == "acp" {
					var agent Agent
					agent, title = acpAgent(t, "acp", "")
					// The fake adapter says that it runs this model.
					model = "opus"
					agent.Budget, agent.DollarsMustHold = budget, ofRepository
					var result acpResult
					result, err = acpRun(t, agent, "silent")
					code = result.code
				} else {
					agent := scripted(t, test.harness, "", test.reports...)
					agent.Budget, agent.DollarsMustHold = budget, ofRepository
					code, err = agent.Run(t.Context(), "system", "task", 0, io.Discard, io.Discard, filepath.Join(t.TempDir(), contract.UsageFile), noACP)
				}
				if ofRepository {
					requireUnknownCostError(t, code, err, title, model)
				} else if code != 0 || err != nil {
					t.Errorf("code = %d, err = %v, want the agent of a person to work to its end", code, err)
				}
			})
		}
	}
}

func TestAnACPAgentAtACostOfZeroNeedsAPriceForItsTokens(t *testing.T) {
	custom, title := acpAgent(t, "acp", "")
	claude := Agent{Agent: contract.Agent{Name: "implement", AgentOptions: contract.AgentOptions{Harness: "claude"}}}
	// The fake adapter says that it runs this model.
	const model = "opus"
	priced := []runnerv1.Price{{Model: model, Input: 2, Output: 10}}
	for name, test := range map[string]struct {
		turn    string
		prices  []runnerv1.Price
		tokens  int64
		cost    float64
		unknown bool
	}{
		"no price":                         {turn: "no_cost", tokens: 1000000, unknown: true},
		"a price":                          {turn: "no_cost", prices: priced, tokens: 1000000, cost: 2},
		"a price and tokens with no split": {turn: "no_cost_no_split", prices: priced, tokens: 1000000, unknown: true},
		"a price and no tokens at all":     {turn: "no_cost_no_tokens", prices: priced, unknown: true},
	} {
		for title, agent := range map[string]Agent{title: custom, contract.HarnessTitle("claude"): claude} {
			for _, ofRepository := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, %s, of a repository %t", agent.Harness, name, ofRepository), func(t *testing.T) {
					agent.Prices, agent.Budget, agent.DollarsMustHold = test.prices, &runnerv1.Budget{USD: new(5.0)}, ofRepository
					result, err := acpRun(t, agent, test.turn)
					if result.usage.Tokens != test.tokens || math.Abs(result.usage.Cost-test.cost) > 1e-9 || result.usage.CostUnknown != test.unknown {
						t.Errorf("usage = %+v, want %d tokens at a cost of %v, unknown %t", result.usage, test.tokens, test.cost, test.unknown)
					}
					if ofRepository && test.unknown {
						requireUnknownCostError(t, result.code, err, title, model)
					} else if result.code != 0 || err != nil {
						t.Errorf("code = %d, err = %v, want the agent to work to its end", result.code, err)
					}
				})
			}
		}
	}
}

func TestAClaudeAgentOfARepositoryWorksUntilItsResultHasTheCost(t *testing.T) {
	agent := scripted(t, "claude", "", claudeMessage, strings.Replace(claudeMessage, "m1", "m2", 1),
		`{"type":"result","subtype":"success","num_turns":2,"total_cost_usd":0.5,"usage":{"input_tokens":2000,"output_tokens":40}}`)
	agent.Budget, agent.DollarsMustHold = &runnerv1.Budget{USD: new(5.0)}, true
	usagePath := filepath.Join(t.TempDir(), contract.UsageFile)
	code, err := agent.Run(t.Context(), "system", "task", 0, io.Discard, io.Discard, usagePath, noACP)
	if usage := readUsage(usagePath); code != 0 || err != nil || usage.Cost != 0.5 || usage.CostUnknown {
		t.Fatalf("code = %d, err = %v, usage = %+v", code, err, usage)
	}
}

func TestAPiAgentOfAPersonStopsAtItsLimitInDollarsWhenItsModelHasAPrice(t *testing.T) {
	agent := scripted(t, "pi", "", piMessage(1000000, 0))
	agent.Budget, agent.Prices = &runnerv1.Budget{USD: new(1.0)}, []runnerv1.Price{{Model: localModel, Input: 2, Output: 10}}
	var out bytes.Buffer
	code, err := agent.Run(t.Context(), "system", "task", 0, &out, io.Discard, filepath.Join(t.TempDir(), contract.UsageFile), noACP)
	if code == 0 || err != nil || !strings.Contains(out.String(), "Stopped: over budget ($2.00 of $1.00)") {
		t.Fatalf("code = %d, err = %v, output = %q", code, err, out.String())
	}
}
