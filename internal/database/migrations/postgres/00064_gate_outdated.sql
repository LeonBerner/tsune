-- +goose Up

-- gate_outdated is 1 when commits came to the branch after a person approved the gate, so the approval
-- no longer counts. The next run of the job resets it.
ALTER TABLE jobs ADD COLUMN gate_outdated INTEGER NOT NULL DEFAULT 0;
