-- +goose Up

-- gate_plan is the jobs that an approval starts, as JSON. Tsune worked them out when the run paused at a gate.
ALTER TABLE runs ADD COLUMN gate_plan TEXT NOT NULL DEFAULT '';
