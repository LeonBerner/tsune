package jobs

type Step struct {
	Name string `json:"name"`
	Gate bool   `json:"gate,omitempty"`
}

// Work is how far the change of a run went in its pipeline.
type Work struct {
	// Steps is the list of the run that saved the change.
	Steps []Step
	// Stopped is the step where that run stopped.
	Stopped string
	// Finished says that the run went through all its steps.
	Finished bool
	// Approved says that a person approved the gate where the run stopped.
	Approved bool
}

func (w Work) WentThrough() []Step { return nil }

// MayStart gives a *GateLeftOutError. An empty from means after the last step.
func (w Work) MayStart(now []Step, from string) error { return nil }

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

func (e *GateLeftOutError) Error() string { return "" }
