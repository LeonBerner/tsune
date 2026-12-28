package jobstore

import (
	"context"

	"github.com/LeonBerner/tsune/internal/jobs/record"
)

func (s *Store) KeepRepositoryFiles(ctx context.Context, jobID string, files record.Snapshot, commit string) (record.Job, error) {
	return s.Job(ctx, jobID)
}
