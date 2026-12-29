package factory

import (
	"fmt"
	"slices"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

// checkWorkPart keeps each guardrail out of the steps that a repository can replace.
func checkWorkPart(work []string, steps []rawStep, mergeGateRun string, sendBackTo map[string]string) error {
	indexOf := func(name string) int {
		return slices.IndexFunc(steps, func(step rawStep) bool { return step.name == name })
	}
	judged := indexOf(mergeGateRun)
	for i, name := range work {
		at := indexOf(name)
		switch {
		case at < 0:
			return fmt.Errorf("work: no step is named %q", name)
		case slices.Contains(work[:i], name):
			return fmt.Errorf("work: step %s is in the list twice", name)
		case name == checkoutStep:
			return fmt.Errorf("step %s: work cannot name it, because it fetches the code for all other steps", name)
		case steps[at].agent == "":
			return fmt.Errorf("step %s: work can name only steps with agent:, and never one with run, a gate or a trigger", name)
		case judged >= 0 && at >= judged:
			return fmt.Errorf("step %s: work cannot name a step of the merge gate run", name)
		case i > 0 && at != indexOf(work[i-1])+1:
			return fmt.Errorf("work: step %s must come directly after step %s, because the steps of the work part follow each other", name, work[i-1])
		}
	}
	if len(work) == 0 || work[0] != steps[0].name {
		return nil
	}
	for _, step := range steps {
		if target := sendBackTo[step.name]; slices.Contains(work, target) {
			return fmt.Errorf("step %s: the gate sends a job back to step %s of the work part, so the work part cannot start with %s, the first step of the pipeline", step.name, target, work[0])
		}
	}
	return nil
}

// optionsOfWork are what each work step sets itself, which its place in Steps joins with the options of the pipeline.
func optionsOfWork(work []string, steps []rawStep) map[string]contract.AgentOptions {
	if len(work) == 0 {
		return nil
	}
	own := make(map[string]contract.AgentOptions, len(work))
	for _, step := range steps {
		if slices.Contains(work, step.name) {
			own[step.name] = step.options
		}
	}
	return own
}
