package tui

import (
	"context"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

// Question is what the server asked when the person pressed the key of a decision.
type Question interface {
	Page() *tsunev1.GetJobResponse
	// Change is the change of the run of Page.
	Change() *tsunev1.GetGateChangeResponse
	// Send sends the decision one time, for the run of Page.
	Send(ctx context.Context) Answered
}

// NoQuestion says why nobody can answer now. Reason is safe to show, and Page is nil if it is not known.
type NoQuestion struct {
	Page   *tsunev1.GetJobResponse
	Reason string
}

type Outcome int

const (
	Taken Outcome = iota + 1
	Refused
	// NotKnown says that no answer came. Nobody knows if the server took the decision.
	NotKnown
	// NotClear says that the server answered with an error. Nobody knows if it took the decision.
	NotClear
)

// Answered has the page of the job after the call, if the server gave one. Reason is safe to show.
type Answered struct {
	Outcome Outcome
	Page    *tsunev1.GetJobResponse
	Reason  string
}

// Unconfirmed is an error of Run. The program ended before the server confirmed this decision.
type Unconfirmed struct {
	Job      string
	Decision jobwords.Decision
}

func (u *Unconfirmed) Error() string { return "the server did not confirm the decision about " + u.Job }
