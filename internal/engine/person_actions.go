package engine

import (
	"context"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

const maxMessageBytes = 4 << 10

// PersonActions does what a person asks of a job that waits or that ended.
type PersonActions struct {
	Access WritableJobs
	Jobs   interface {
		LatestCheckpoint(ctx context.Context, jobID string) (string, *runnerv1.Checkpoint, error)
	}
	Judge   JobJudge
	Signals JobSignals
}

type JobJudge interface {
	JobFactory(ctx context.Context, job record.Job) (*factory.Factory, error)
	// Answers is what Tsune would take from a person now.
	Answers(ctx context.Context, job record.Job) (Answers, error)
}

type Answers struct {
	// ApprovalRefused says why Tsune refuses an approval, with the way that is left.
	ApprovalRefused string
	SendBackTo      string
	// RerunSteps are the steps from which a failed job can run again, in order.
	RerunSteps []string
}

func (e *Engine) JobFactory(ctx context.Context, job record.Job) (*factory.Factory, error) {
	return e.currentFactory(), nil
}

func (e *Engine) Answers(ctx context.Context, job record.Job) (Answers, error) {
	return Answers{SendBackTo: sendBackStep(e.currentFactory(), job)}, nil
}
