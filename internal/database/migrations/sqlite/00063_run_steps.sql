-- +goose Up

-- steps is the steps before the merge gate run that the pipeline had when Tsune queued the run, as a JSON list.
ALTER TABLE runs ADD COLUMN steps TEXT NOT NULL DEFAULT '';
