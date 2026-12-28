-- +goose Up

-- repository_files is the hash of the files of its repository that the job uses, which factory_snapshots
-- keeps. '' means that the job reads them at its next run. An empty set of files has a hash too.
ALTER TABLE jobs ADD COLUMN repository_files TEXT NOT NULL DEFAULT '';
CREATE INDEX jobs_repository_files ON jobs(repository_files) WHERE repository_files <> '';
