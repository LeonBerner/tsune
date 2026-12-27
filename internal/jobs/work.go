package jobs

import (
	"fmt"
	"slices"
)

// Step is one step before the merge gate run of a pipeline. Its command is not here, so a new command keeps an approval.
type Step struct {
	Name string `json:"name"`
	Gate bool   `json:"gate,omitempty"`
}

// Work is how far the change of a run went in its pipeline.
type Work struct {
	// Steps is the list of the run that saved the change. It is empty when Tsune does not know it.
	Steps []Step
	// Stopped is the step where that run stopped.
	Stopped string
	// Finished says that the run went through all its steps.
	Finished bool
	// Approved says that a person approved the gate where the run stopped.
	Approved bool
}

func (w Work) WentThrough() []Step {
	if w.Finished {
		return w.Steps
	}
	stopped := StepIndex(w.Steps, w.Stopped)
	switch {
	case stopped < 0:
		return nil
	case w.Approved && w.Steps[stopped].Gate:
		return w.Steps[:stopped+1]
	}
	return w.Steps[:stopped]
}

// MayStart is nil when a run of the pipeline now can start at from with the change of w. An empty from
// means after the last step. Any other answer is a *GateLeftOutError.
func (w Work) MayStart(now []Step, from string) error {
	before := now
	if from != "" {
		start := StepIndex(now, from)
		if start < 0 {
			return &GateLeftOutError{Kind: StepGone, Step: from}
		}
		before = now[:start]
	}
	covered, same := SameSteps(w.WentThrough(), now), SameSteps(w.Steps, now)
	for at, step := range before {
		switch {
		case !step.Gate || at < covered:
		case at < same || len(w.Steps) == 0:
			return &GateLeftOutError{Kind: GateNotApproved, Gate: step.Name}
		default:
			return &GateLeftOutError{Kind: PipelineChanged, Gate: step.Name, Step: now[same].Name}
		}
	}
	return nil
}

// SameSteps is how many steps both lists start with.
func SameSteps(one, other []Step) int {
	same := 0
	for same < min(len(one), len(other)) && one[same] == other[same] {
		same++
	}
	return same
}

func StepIndex(steps []Step, name string) int {
	return slices.IndexFunc(steps, func(step Step) bool { return step.Name == name })
}

type GateLeftOut int

const (
	PipelineChanged GateLeftOut = iota
	GateNotApproved
	StepGone
)

type GateLeftOutError struct {
	Kind GateLeftOut
	// Gate is the first gate of now that the work does not cover. It is empty for StepGone.
	Gate string
	// Step is the first step of now that differs from the list, or from for StepGone. It is empty for GateNotApproved.
	Step string
}

func (e *GateLeftOutError) Error() string {
	switch e.Kind {
	case PipelineChanged:
		return fmt.Sprintf("the pipeline changed at step %q since this job saved its change, and no approval of gate %q covers that", e.Step, e.Gate)
	case StepGone:
		return fmt.Sprintf("step %q is no longer in the pipeline", e.Step)
	}
	return fmt.Sprintf("nobody approved gate %q for this change", e.Gate)
}
