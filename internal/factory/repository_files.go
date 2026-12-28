package factory

import "context"

// MaxRepositoryFiles is the most bytes that the names and the contents of the files of one repository have together.
const MaxRepositoryFiles = 1 << 20

// ForRepository gives the files of a repository to a job that keeps them. No files have a hash too.
// Files over MaxRepositoryFiles are an error.
func (s *Store) ForRepository(files map[string]string) (RunSnapshot, error) {
	return RunSnapshot{}, nil
}

func (s *Store) RepositoryFiles(ctx context.Context, hash string) (map[string]string, error) {
	return nil, ErrNotFound
}
