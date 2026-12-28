package agentrunner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
)

const (
	lostRunError = "the runner restarted and lost this run"
	// maxLostReports is how many lost runs are reported at once, within the
	// 16 messages of a stream the control plane answers at a time.
	maxLostReports = 8
)

func (l *Local) Lock() (io.Closer, error) { return l.config.Lock() }

// RecoverLost must run under Lock, before the runner takes a run.
func (l *Local) RecoverLost(ctx context.Context, report func(context.Context, runnerv1.Completion) error, log io.Writer) {
	lines := &lineLog{out: log}
	lost, err := runIDsIn(filepath.Join(l.config.DataDirectory, "runs"))
	if err != nil {
		lines.printf("tsune: warning: could not look for lost runs: %v\n", err)
		return
	}
	// The processes of every lost run stop before any is reported, so a slow
	// report cannot let one run's leftovers overlap its replacement.
	var stopped []string
	for i, runID := range lost {
		if ctx.Err() != nil {
			lines.printf("tsune: warning: kept %d lost runs for the next start: %v\n", len(lost)-i, ctx.Err())
			break
		}
		if err := runner.OwnerRecordIn(l.runDirectory(runID)).Stop(ctx, l.users); err != nil {
			lines.printf("tsune: warning: kept lost run %s: could not stop its processes: %v\n", runID, err)
			continue
		}
		stopped = append(stopped, runID)
	}
	var reports sync.WaitGroup
	slots := make(chan struct{}, maxLostReports)
	for _, runID := range stopped {
		slots <- struct{}{}
		reports.Go(func() {
			defer func() { <-slots }()
			if err := report(ctx, runnerv1.Completion{RunID: runID, State: runner.StateCancelled, Error: lostRunError}); err != nil {
				lines.printf("tsune: warning: kept lost run %s: could not report it: %v\n", runID, err)
				return
			}
			// The run's own directory goes last: while it is there, the next
			// start finds the run again.
			err := runner.RemoveAll(l.workDirectory(runID))
			if err == nil {
				err = runner.RemoveAll(l.runDirectory(runID))
			}
			if err != nil {
				lines.printf("tsune: warning: reported lost run %s, but could not remove its files: %v\n", runID, err)
				return
			}
			lines.printf("tsune: reported run %s, which an earlier runner lost, and removed its files\n", runID)
		})
	}
	reports.Wait()
	l.sweepWork(lines)
}

func (l *Local) sweepWork(log *lineLog) {
	stray, err := runIDsIn(filepath.Join(l.config.DataDirectory, "work"))
	if err != nil {
		log.printf("tsune: warning: could not look for stray workspaces: %v\n", err)
		return
	}
	for _, runID := range stray {
		if _, err := os.Lstat(l.runDirectory(runID)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := runner.RemoveAll(l.workDirectory(runID)); err != nil {
			log.printf("tsune: warning: could not remove the stray workspace of run %s: %v\n", runID, err)
		}
	}
}

func (l *Local) runDirectory(runID string) string {
	return filepath.Join(l.config.DataDirectory, "runs", runID)
}

func (l *Local) workDirectory(runID string) string {
	return filepath.Join(l.config.DataDirectory, "work", runID)
}

func runIDsIn(directory string) ([]string, error) {
	entries, err := os.ReadDir(directory)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var runIDs []string
	for _, entry := range entries {
		if entry.IsDir() && runnerv1.ValidRunID(entry.Name()) {
			runIDs = append(runIDs, entry.Name())
		}
	}
	return runIDs, nil
}

type lineLog struct {
	mu  sync.Mutex
	out io.Writer
}

func (l *lineLog) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.out, format, args...)
}
