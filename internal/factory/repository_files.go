package factory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// MaxRepositoryFiles is the most bytes that the names and the contents of the files of one repository have together.
const MaxRepositoryFiles = 4 << 20

// A string in JSON would lose the bytes that are not UTF-8.
type repositoryFile struct {
	Name    []byte `json:"name"`
	Content []byte `json:"content"`
}

// ForRepository gives the files of a repository to a job that keeps them. No files have a hash too.
// Files over MaxRepositoryFiles are an error.
func (s *Store) ForRepository(files map[string]string) (RunSnapshot, error) {
	sorted := make([]repositoryFile, 0, len(files))
	if err := checkRepositorySize("the agents, skills and pipelines in .tsune/", files, MaxRepositoryFiles); err != nil {
		return RunSnapshot{}, err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		sorted = append(sorted, repositoryFile{[]byte(name), []byte(files[name])})
	}
	body, err := json.Marshal(sorted)
	if err != nil {
		return RunSnapshot{}, err
	}
	return s.ForRun(hashOf(body), body), nil
}

func (s *Store) RepositoryFiles(ctx context.Context, hash string) (map[string]string, error) {
	body, err := s.Snapshot(ctx, hash)
	if err != nil {
		return nil, err
	}
	if hashOf(body) != hash {
		return nil, fmt.Errorf("the repository files %s are %w: they do not match their hash", hash, ErrDamaged)
	}
	var stored []repositoryFile
	if err := json.Unmarshal(body, &stored); err != nil {
		return nil, fmt.Errorf("the repository files %s are %w: %w", hash, ErrDamaged, err)
	}
	files := make(map[string]string, len(stored))
	for _, file := range stored {
		files[string(file.Name)] = string(file.Content)
	}
	return files, nil
}

func checkRepositorySize(what string, files map[string]string, limit int) error {
	size, largest := 0, ""
	for _, name := range slices.Sorted(maps.Keys(files)) {
		size += len(name) + len(files[name])
		if len(files[name]) >= len(files[largest]) {
			largest = name
		}
	}
	if size <= limit {
		return nil
	}
	return fmt.Errorf("%s must have at most %d KiB together, names included, and they have %d KiB: the largest file is \"%s\" with %d KiB",
		what, limit>>10, kibibytes(size), ofRepository(largest), kibibytes(len(files[largest])))
}

func kibibytes(size int) int { return (size + 1023) >> 10 }

func hashOf(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
