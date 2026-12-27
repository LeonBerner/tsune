// Package decision sends a decision only for what the person read, for each client of the API.
package decision

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type Kind int

const (
	Approve Kind = iota + 1
	Deny
	SendBack
	Merge
	AllowPush
)

// Revision is the oldest one whose server shows the whole question, and an older server hides a part with no word.
func (k Kind) Revision() int32 { return 0 }

type Jobs interface {
	GetJob(context.Context, *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error)
	GetGateChange(context.Context, *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error)
	ApproveGate(context.Context, *connect.Request[tsunev1.ApproveGateRequest]) (*connect.Response[tsunev1.ApproveGateResponse], error)
	DenyGate(context.Context, *connect.Request[tsunev1.DenyGateRequest]) (*connect.Response[tsunev1.DenyGateResponse], error)
	SendBackGate(context.Context, *connect.Request[tsunev1.SendBackGateRequest]) (*connect.Response[tsunev1.SendBackGateResponse], error)
	MergePullRequest(context.Context, *connect.Request[tsunev1.MergePullRequestRequest]) (*connect.Response[tsunev1.MergePullRequestResponse], error)
	RerunJob(context.Context, *connect.Request[tsunev1.RerunJobRequest]) (*connect.Response[tsunev1.RerunJobResponse], error)
}

// Question can hold escape sequences of an agent, so pass each line through termtext.OneLine, and start no line of the screen with it.
type Question struct {
	Kind Kind
	Page *tsunev1.GetJobResponse
	// Change is nil for a merge and for a held push, because the API does not show their change.
	Change *tsunev1.GetGateChangeResponse
	// Read is the run that the decision names, or for a merge the whole ID of the commit.
	Read string
}

type Answer struct {
	// Text is the reason, or the message of SendBack.
	Text string
	// Budget is only for AllowPush.
	Budget *tsunev1.Budget
}

// NotAskedError says that the job does not ask for this decision now.
type NotAskedError struct{ Page *tsunev1.GetJobResponse }

func (e *NotAskedError) Error() string { return "the job does not ask for this decision now" }

// UnnamedError says that the server names no run or no commit, so the decision could count for another one.
type UnnamedError struct{ Page *tsunev1.GetJobResponse }

func (e *UnnamedError) Error() string { return "the server does not name what the decision is about" }

// NotShownError says that a part of the question is not known, so nobody can decide about it here.
type NotShownError struct {
	What string
	Err  error
}

func (e *NotShownError) Error() string { return e.What }
func (e *NotShownError) Unwrap() error { return e.Err }

// MovedOnError says that the job asks about another run or commit than the one that the person read.
type MovedOnError struct{ Read, Now string }

func (e *MovedOnError) Error() string { return "the job moved on" }

var errNotBuilt = errors.New("not built yet")

// Ask reads the question. After that, nothing reads it again.
func Ask(ctx context.Context, jobs Jobs, jobID string, kind Kind) (*Question, error) {
	return nil, errNotBuilt
}

// Names checks a run or a commit that the person read earlier. A commit can be the start of its ID.
func (q *Question) Names(read string) error { return errNotBuilt }

// Send sends the decision one time, and gives the answer or the error of the server as it is.
func (q *Question) Send(ctx context.Context, jobs Jobs, answer Answer) (proto.Message, error) {
	return nil, errNotBuilt
}
