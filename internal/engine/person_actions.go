package engine

import (
	"context"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
)

const maxMessageBytes = 4 << 10

// PersonActions does what a person asks of a job that waits or that ended.
type PersonActions struct {
	Access WritableJobs
	Jobs   interface {
		LatestCheckpoint(ctx context.Context, jobID string) (string, *runnerv1.Checkpoint, error)
		GatePlans(ctx context.Context, jobID string) ([]record.GatePlan, error)
	}
	Judge   JobJudge
	Signals JobSignals
}

type WritableJobs interface {
	Writable(ctx context.Context, id string, actsFor jobs.ActsFor, action string) (record.Job, error)
}

type JobSignals interface {
	Signal(ctx context.Context, jobID string, signal orchestrator.Signal) (record.Job, error)
}

type JobJudge interface {
	// Answers is what Tsune would take from a person now.
	Answers(ctx context.Context, job record.Job) (Answers, error)
}

type Answers struct {
	// ApprovalRefused says why Tsune refuses an approval, with the way that is left.
	ApprovalRefused string
	// SendBackTo is empty when the gate cannot send the job back.
	SendBackTo string
	// RerunSteps are the steps from which a failed job can run again, in order.
	RerunSteps []string
	// RerunFrom is the one of RerunSteps that the text of Tsune names, or empty for a run from the first step.
	RerunFrom string
}

func (e *Engine) Answers(ctx context.Context, job record.Job) (Answers, error) {
	if job.State != jobs.Waiting && job.State != jobs.Failed {
		return Answers{}, nil
	}
	judged, err := e.judge(ctx, job.ID)
	if err != nil {
		return Answers{}, err
	}
	return judged.answers(), nil
}
