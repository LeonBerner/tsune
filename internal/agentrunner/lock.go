package agentrunner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const runnerLockFile = "runner.lock"

var errDataDirectoryInUse = errors.New("another local runner, such as the one of tsune start, or tsune runner check, is using it")

// Lock holds the data directory. A runner takes every run that it finds there at its start for a lost
// one, so two runners that share the directory would stop each other's runs.
func (s Settings) Lock() (io.Closer, error) {
	if err := os.MkdirAll(s.DataDirectory, 0o700); err != nil {
		return nil, fmt.Errorf("data_directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(s.DataDirectory, runnerLockFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("data_directory: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = errDataDirectoryInUse
		}
		return nil, fmt.Errorf("data_directory: lock %s: %w", s.DataDirectory, err)
	}
	return file, nil
}
