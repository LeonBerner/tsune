-- +goose Up

-- A person merges a pull request only on the forge, so Tsune writes no other merged_by than tsune.
-- An old job can still have person there, which the API shows as empty.
ALTER TABLE jobs DROP COLUMN sent_merge;
ALTER TABLE jobs DROP COLUMN merged_by_user;
