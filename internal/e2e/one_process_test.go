//go:build darwin || linux

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/fleet"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/runs"
	"github.com/LeonBerner/tsune/internal/sandboxtest"
)

func startOneProcess(t *testing.T, chosen options) *crashable {
	t.Helper()
	chosen.oneProcess = true
	found := prepare(t, chosen)
	c := found.startPlaneProcess(t, chosen)
	c.data = filepath.Join(found.root, "runner-data")
	c.wantRunnerOfStart(t)
	return c
}

func (s *system) wantRunnerOfStart(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		runners, err := fleet.New(s.db, s.store).Runners(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(runners) == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the runners are %+v, want the one that start runs", runners)
		}
	}
}

func isHeld(t *testing.T, path string) bool {
	t.Helper()
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
}

func TestARunThatTheEndOfTheProcessCutsShortPassesAfterTheNextStart(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, c *crashable, jobID string, lives func() bool){
		"Ctrl+C": func(t *testing.T, c *crashable, jobID string, lives func() bool) {
			if err := c.process.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			select {
			case <-c.exited:
			case <-time.After(30 * time.Second):
				t.Fatal("the process did not end")
			}
			if code := c.process.ProcessState.ExitCode(); code != 0 {
				t.Errorf("exit code = %d, want 0", code)
			}
			if lives() {
				t.Error("the step lives on after the process")
			}
			if history, err := c.store.RunsOf(t.Context(), jobID); err != nil || len(history) == 0 || history[0].Status != runs.Interrupted {
				t.Fatalf("runs = %+v, err = %v; want the run reported before the server ended", history, err)
			}
			c.start(t)
		},
		"a crash": func(t *testing.T, c *crashable, _ string, lives func() bool) {
			c.restart(t)
			eventually(t, "the step of the dead process to stop", func() bool { return !lives() })
		},
	} {
		t.Run(name, func(t *testing.T) {
			sandboxtest.Need(t)
			output := t.TempDir()
			c := startOneProcess(t, options{
				factory: lingeringFactory(output),
				runner:  fmt.Sprintf("sandbox:\n  read: [%q]\n  write: [%q]\n", os.Args[0], output),
			})
			lives := func() bool { return isHeld(t, filepath.Join(output, "held")) }
			job := c.startJob(t, "api:lingering", "lingering")
			eventually(t, "the step to start", lives)

			end(t, c, job.ID, lives)

			c.waitForState(t, job.ID, jobs.Done)
			if history, err := c.store.RunsOf(t.Context(), job.ID); err != nil || len(history) != 2 || history[0].Status != runs.Interrupted || history[1].Status != runs.Succeeded {
				t.Errorf("runs = %+v, err = %v; want the one that ended early and a new one", history, err)
			}
		})
	}
}

func TestAStepReadsNoFileOfTheServerInItsProcess(t *testing.T) {
	sandboxtest.Need(t)
	const files = "jobs.db jobs.db-wal jobs.db-shm config.yaml runner.yaml state/commands.token"
	c := startOneProcess(t, options{
		runner: "sandbox:\n  read: [.]\n",
		factory: func(t *testing.T, directory string) {
			root := filepath.Dir(directory)
			writeFile(t, filepath.Join(root, "beside"), "beside the files\n", 0o600)
			writeFile(t, filepath.Join(directory, "pipelines", "look.yaml"), fmt.Sprintf(`description: Test.
steps:
  - name: look
    run: |
      cd '%s' && cat beside || exit 3
      for file in %s; do
        if cat "$file" > /dev/null 2>&1; then echo "a step read $file"; seen=1; fi
      done
      exit "${seen:-0}"
`, root, files), 0o600)
		},
	})
	for file := range strings.FieldsSeq(files) {
		if _, err := os.Stat(filepath.Join(filepath.Dir(c.configPath), file)); err != nil {
			t.Fatalf("this test proves nothing: %v", err)
		}
	}
	c.waitForState(t, c.startJob(t, "api:look", "look").ID, jobs.Done)
}
