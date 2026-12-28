-- +goose Up

-- branch_head is the commit of the job's branch on the forge that the saved work contains. An approval
-- counts for it, and gate_head, the commit at the time of the approval, decides nothing now.
ALTER TABLE run_checkpoints ADD COLUMN branch_head TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs DROP COLUMN gate_head;
