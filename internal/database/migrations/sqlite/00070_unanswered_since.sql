-- +goose Up

-- unanswered_since is when the forge first gave no answer to the read of the files of the repository.
-- NULL means that the job does not wait for an answer.
ALTER TABLE jobs ADD COLUMN unanswered_since TEXT;
