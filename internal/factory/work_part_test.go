package factory

import (
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

const workBase = `description: Build and publish.
merge_gate_run: judge
%s
steps:
  - name: checkout
    run: checkout.sh
  - name: plan
    agent: work
  - name: implement
    agent: work
  - name: scripted
    run: tsune agent work
  - name: check
    run: check.sh
  - name: approve
    gate: Ship it?
  - name: publish
    agent: work
  - name: start
    trigger: other
  - name: judge
    agent: work
  - name: merge
    run: tsune merge --require-gate
`

func withWork(base, child string) map[string]string {
	files := map[string]string{
		"agents/work.md":       workAgent,
		"agents/other.md":      workAgent,
		"pipelines/base.yaml":  strings.Replace(workBase, "%s", base, 1),
		"pipelines/other.yaml": "description: Other.\nsteps:\n  - name: go\n    run: go.sh\n",
	}
	if child != "" {
		files["pipelines/child.yaml"] = "extends: base\n" + child
	}
	return files
}

func TestAPipelineNamesItsWorkPart(t *testing.T) {
	const both = "work: [plan, implement]"
	for _, test := range []struct {
		name, base, child string
		want              []string
	}{
		{"no key", "", "", nil},
		{"an empty list", "work: []", "", nil},
		{"one step", "work: [implement]", "", []string{"implement"}},
		{"steps that follow each other", both, "", []string{"plan", "implement"}},
		{"extends inherits the list", both, "timeout: 1h\n", []string{"plan", "implement"}},
		{"a child sets its own list", both, "work: [implement]\n", []string{"implement"}},
		{"a child sets a list that its base does not have", "", "work: [implement]\n", []string{"implement"}},
		{"a child removes the work part", both, "work: []\n", nil},
		{"a step before the list does not join by itself", both, "steps:\n  - name: look\n    before: plan\n    agent: other\n", []string{"plan", "implement"}},
		{"a step after the list does not join by itself", both, "steps:\n  - name: review\n    after: implement\n    agent: other\n", []string{"plan", "implement"}},
		{"a child adds its own step to the list", both, "work: [look, plan, implement]\nsteps:\n  - name: look\n    before: plan\n    agent: other\n", []string{"look", "plan", "implement"}},
		{"a child gives a work step another agent", both, "steps:\n  - name: implement\n    agent: other\n    timeout: 5m\n", []string{"plan", "implement"}},
		{"the last step before the merge gate run", "work: [publish]", "merge_gate_run: start\nsteps:\n  - name: start\n    run: start.sh\n", []string{"publish"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			name := "base"
			if test.child != "" {
				name = "child"
			}
			pipeline, _ := mustFromSources(t, withWork(test.base, test.child)).Pipeline(name)
			if !slices.Equal(pipeline.Work, test.want) {
				t.Errorf("the work part is %q, want %q", pipeline.Work, test.want)
			}
		})
	}
}

func TestAWorkPartThatCouldHoldAGuardrailStopsTheLoad(t *testing.T) {
	const both = "work: [plan, implement]"
	for _, test := range []struct {
		name, base, child string
		want              []string
	}{
		{"a step with run", "work: [check]", "", []string{"base", "step check"}},
		{"a step with run beside an agent step", "work: [implement, scripted]", "", []string{"base", "step scripted"}},
		{"a step with run that only starts an agent", "work: [scripted]", "", []string{"base", "step scripted"}},
		{"a gate", "work: [approve]", "", []string{"base", "step approve"}},
		{"a trigger", "work: [start]", "", []string{"base", "step start"}},
		{"a step that does not exist", "work: [implement, polish]", "", []string{"base", "polish"}},
		{"a step in another case", "work: [Implement]", "", []string{"base", "Implement"}},
		{"a step twice", "work: [implement, implement]", "", []string{"base", "implement"}},
		{"steps that do not follow each other", "work: [implement, publish]", "", []string{"base", "publish"}},
		{"steps in another order", "work: [implement, plan]", "", []string{"base", "plan"}},
		{"the first step of the merge gate run", "work: [judge]", "", []string{"base", "step judge"}},
		{"one name and no list", "work: implement", "", []string{"base", "line 3"}},
		{"an item with no value", "work: [implement, null]", "", []string{"base", "work"}},
		{"no value", "work:", "", []string{"base", "work"}},
		{"null", "work: null", "", []string{"base", "work"}},
		{"a child gives the list of its base no value", both, "work:\n", []string{"child", "work"}},
		{"checkout as an agent step", "", "work: [checkout]\nsteps:\n  - name: checkout\n    agent: work\n", []string{"child", "step checkout"}},
		{"checkout as the first of two agent steps", both, "work: [checkout, plan]\nsteps:\n  - name: checkout\n    agent: work\n", []string{"child", "step checkout"}},
		{"a child gives a work step run", both, "steps:\n  - name: implement\n    run: work.sh\n", []string{"child", "step implement"}},
		{"a child gives a work step the command of its agent", both, "steps:\n  - name: implement\n    run: tsune agent work\n", []string{"child", "step implement"}},
		{"a child makes a gate of a work step", both, "steps:\n  - name: implement\n    gate: Go on?\n", []string{"child", "step implement"}},
		{"a child makes a trigger of a work step", both, "steps:\n  - name: implement\n    trigger: other\n", []string{"child", "step implement"}},
		{"a child puts a step between two work steps", both, "steps:\n  - name: review\n    after: plan\n    run: review.sh\n", []string{"child", "implement"}},
		{"a child starts the merge gate run at a work step", both, "merge_gate_run: implement\nsteps:\n  - name: approve\n    run: ask.sh\n", []string{"child", "step implement"}},
		{"a child names a step with run", both, "work: [check]\n", []string{"child", "step check"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := FromSources(withWork(test.base, test.child))
			if err == nil {
				t.Fatal("the factory loaded")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to name %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "unknown key work") {
				t.Errorf("err = %v, want the loader to know the key", err)
			}
		})
	}
}

func TestCheckoutIsNoWorkStepAlsoWithNoMergeGateRun(t *testing.T) {
	_, err := FromSources(map[string]string{
		"agents/work.md": workAgent, ownPipeline: "description: Build.\nwork: [checkout]\nsteps:\n  - {name: checkout, agent: work}\n  - {name: check, run: check.sh}\n",
	})
	if err == nil || !strings.Contains(err.Error(), "step checkout") {
		t.Errorf("err = %v, want it to refuse the step checkout", err)
	}
}

func TestAPipelineWithNoCheckoutHasNoPanicInItsMergeGate(t *testing.T) {
	defer func() {
		if problem := recover(); problem != nil {
			t.Errorf("MergeGate panics: %v", problem)
		}
	}()
	Pipeline{MergeGateRun: "judge", Steps: []runnerv1.Step{{Name: "build", Run: "tsune agent work"}, {Name: "judge", Run: "judge.sh"}}}.MergeGate()
}

func TestPipelinesWithAnotherWorkPartAreNotEqual(t *testing.T) {
	first, second := Pipeline{Name: "default", Work: []string{"implement"}}, Pipeline{Name: "default", Work: []string{"plan", "implement"}}
	if first.Equal(second) || !first.Equal(first) {
		t.Fatal("Equal does not compare the work part")
	}
}

func TestTheWorkPartOfTheBuiltInPipelineIsImplement(t *testing.T) {
	loaded, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, _ := loaded.Pipeline("default")
	if !slices.Equal(pipeline.Work, []string{"implement"}) {
		t.Fatalf("the work part is %q", pipeline.Work)
	}
}
