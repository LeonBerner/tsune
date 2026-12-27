-- +goose Up

-- A person merges a pull request only on the forge. So merged_by is tsune, or empty when somebody else merged it.
ALTER TABLE jobs DROP COLUMN sent_merge;
ALTER TABLE jobs DROP COLUMN merged_by_user;
