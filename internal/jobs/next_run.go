package jobs

import (
	"errors"
	"time"
)

var ErrNoRunDue = errors.New("the job has an active run, waits to retry or changed since the look at it")

// MayQueueRun refuses with ErrNotWorking or ErrNoRunDue. The caller counts the
// job's active runs under the lock of the job's row.
func (j Job) MayQueueRun(activeRuns int, now time.Time) error {
	if j.State != Working {
		return ErrNotWorking
	}
	if _, waits := j.WaitsToRetry(now); waits || activeRuns > 0 {
		return ErrNoRunDue
	}
	return nil
}

// Seen is what a look at a job read before it decided about the next run.
type Seen struct{ RepositoryFiles string }

// CheckSeen refuses with ErrNoRunDue when the job holds other repository files than the look read, because a run is only
// for the files that its job holds. The caller holds the lock of the job's row.
func (j Job) CheckSeen(seen Seen) error {
	if j.RepositoryFiles != seen.RepositoryFiles {
		return ErrNoRunDue
	}
	return nil
}

// CheckLook is CheckSeen for a look that knows the whole job, as seen. A job with no files has no hash that tells one turn from
// the next, so each change since then refuses the look.
func (j Job) CheckLook(seen Job) error {
	if err := j.CheckSeen(Seen{RepositoryFiles: seen.RepositoryFiles}); err != nil {
		return err
	}
	if j.RepositoryFiles == "" && !j.UpdatedAt.Equal(seen.UpdatedAt) {
		return ErrNoRunDue
	}
	return nil
}

func (j Job) WaitsToRetry(now time.Time) (time.Duration, bool) {
	if j.RetryAt == nil {
		return 0, false
	}
	left := j.RetryAt.Sub(now)
	return left, left > 0
}
