package jobstore

import (
	"context"
	"errors"

	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

func (s *Store) KeepRepositoryFiles(ctx context.Context, seen record.Job, files record.Snapshot, commit string) (record.Job, error) {
	if files == nil {
		return record.Job{}, errors.New("a job cannot keep repository files that nobody read")
	}
	var job record.Job
	err := s.inTx(ctx, func(tx transaction) error {
		var err error
		if job, err = loadJobForUpdate(ctx, tx, seen.ID); err != nil || job.RepositoryFiles != "" {
			return err
		}
		if err := job.CheckLook(seen.Job); err != nil {
			return err
		}
		now := s.now()
		// The run of a job has the steps of the files that the job held when Tsune queued it.
		if err := mayQueueRun(ctx, tx, job, now); err != nil {
			return err
		}
		hash, err := keep(ctx, tx, files)
		if err != nil {
			return err
		}
		job, err = s.decide(ctx, tx, job, jobs.FilesRead{Hash: hash, Commit: commit}, linked{}, now)
		return err
	})
	if err != nil {
		return record.Job{}, err
	}
	return job, nil
}

// The lock keeps the replayed job's files until the eval job holds them, and it comes before keep, as in
// QueueRun.
func replayedFiles(ctx context.Context, tx transaction, replayOf string) (string, error) {
	if replayOf == "" {
		return "", nil
	}
	replayed, err := loadJobForUpdate(ctx, tx, replayOf)
	return replayed.RepositoryFiles, err
}
