package jobstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

func encodeSteps(steps []jobs.Step) (string, error) {
	if len(steps) == 0 {
		return "", nil
	}
	body, err := json.Marshal(steps)
	return string(body), err
}

func decodeSteps(body string) ([]jobs.Step, error) {
	if body == "" {
		return nil, nil
	}
	var steps []jobs.Step
	if err := json.Unmarshal([]byte(body), &steps); err != nil {
		return nil, fmt.Errorf("decode the stored steps of a run: %w", err)
	}
	return steps, nil
}

// The caller of mayStart holds the job's row, so no decision of a person can change the answer.
func mayStart(ctx context.Context, tx transaction, job record.Job, steps []jobs.Step) error {
	switch {
	case job.MergeGateHead != "":
		work, err := workInPullRequest(ctx, tx, job.ID)
		if err != nil {
			return err
		}
		return work.MayStart(steps, "")
	case job.ResumeFromStep != "":
		work, err := savedWork(ctx, tx, job)
		if err != nil {
			return err
		}
		return work.MayStart(steps, job.ResumeFromStep)
	}
	return nil
}

func workInPullRequest(ctx context.Context, tx transaction, jobID string) (jobs.Work, error) {
	latest, err := tx.GetLatestWorkRun(ctx, jobID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && runs.State(latest.Status) != runs.Succeeded {
		return jobs.Work{}, nil
	}
	if err != nil {
		return jobs.Work{}, err
	}
	steps, err := decodeSteps(latest.Steps)
	return jobs.Work{Steps: steps, Finished: true}, err
}

func savedWork(ctx context.Context, tx transaction, job record.Job) (jobs.Work, error) {
	run, err := getRun(ctx, tx, job.ResumeCheckpointRun)
	if errors.Is(err, record.ErrNotFound) {
		return jobs.Work{}, nil
	}
	if err != nil {
		return jobs.Work{}, err
	}
	checkpoint, err := checkpointOf(ctx, tx, run.ID)
	if errors.Is(err, record.ErrNotFound) {
		return jobs.Work{}, nil
	}
	if err != nil {
		return jobs.Work{}, err
	}
	// The approval stays on the job after its run, so it counts only for work that paused at a gate.
	approved := run.Status == runs.Waiting && job.Gate != nil && job.Gate.Decision == jobs.Approved
	return jobs.Work{Steps: run.Steps, Stopped: checkpoint.FailedStep, Approved: approved}, nil
}
