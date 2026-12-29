-- +goose Up

-- The program names no playbook, so a run no longer reports which one its agent followed.
ALTER TABLE runs DROP COLUMN route;
