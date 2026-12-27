package jobwords

// Decision is the answer of a person at a gate.
type Decision int

const (
	Approval Decision = iota + 1
	Denial
)
