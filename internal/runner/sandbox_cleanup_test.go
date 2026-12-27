package runner

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

// pipeSandbox gives each command the end of a pipe, so its cleanup sees if a process still runs.
type pipeSandbox struct {
	t *testing.T
	// notStarted is the number of the command that does not start, from 1.
	notStarted int
	wrapping   func()

	mu               sync.Mutex
	wrapped, cleaned int
	written          string
}

func (s *pipeSandbox) Wrap(command []string, files []*os.File) ([]string, []*os.File, func()) {
	reader, writer, err := os.Pipe()
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	command = append([]string{"/bin/sh", "-c", fmt.Sprintf(`printf started, >&%d; exec "$@"`, 3+len(files)), "sh"}, command...)
	if s.wrapped++; s.wrapped == s.notStarted {
		command = []string{"/nowhere/program"}
	}
	if s.wrapping != nil {
		s.wrapping()
	}
	return command, append(files[:len(files):len(files)], writer), func() {
		_ = writer.Close()
		_ = reader.SetReadDeadline(time.Now().Add(5 * time.Second))
		body, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			s.t.Errorf("the cleanup ran before the command ended: %v", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cleaned++
		s.written += string(body)
	}
}

func (s *pipeSandbox) WrapStep(_ context.Context, command []string, files []*os.File) ([]string, []*os.File, func(), error) {
	wrapped, inherited, cleanup := s.Wrap(command, files)
	return wrapped, inherited, cleanup, nil
}

func (s *pipeSandbox) Watch() func(bool) string { return func(bool) string { return "" } }

func TestEachEndOfAStepRunsTheCleanupOfTheSandbox(t *testing.T) {
	for name, test := range map[string]struct {
		script       string
		timeout      time.Duration
		notStarted   int
		cancelBefore bool
		cancelAfter  time.Duration
		want         string
	}{
		"it succeeds":                    {script: "exit 0", want: StateSucceeded},
		"it fails":                       {script: "exit 3", want: StateFailed},
		"it leaves a process behind":     {script: "sleep 30 & exit 0", want: StateSucceeded},
		"it does not start":              {script: "exit 0", notStarted: 1, want: StateFailed},
		"it is cancelled before a start": {script: "exit 0", cancelBefore: true, want: StateCancelled},
		"it is cancelled":                {script: "sleep 30", cancelAfter: 200 * time.Millisecond, want: StateCancelled},
		"it times out":                   {script: "sleep 30", timeout: 200 * time.Millisecond, want: StateTimedOut},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			sandbox := &pipeSandbox{t: t, notStarted: test.notStarted}
			if test.cancelBefore {
				sandbox.wrapping = cancel
			}
			if test.cancelAfter > 0 {
				time.AfterFunc(test.cancelAfter, cancel)
			}
			result, _ := Execute(ctx, Options{
				Directory: t.TempDir(), DataDirectory: t.TempDir(), Environment: os.Environ(),
				Command: Command{Name: "step", Args: []string{"sh", "-c", test.script}, Timeout: cmp.Or(test.timeout, testTimeout)},
				Stdout:  &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Sandbox: sandbox,
			})
			if result.State != test.want {
				t.Errorf("state = %s, want %s", result.State, test.want)
			}
			if sandbox.wrapped != 1 || sandbox.cleaned != 1 {
				t.Errorf("%d commands had %d cleanups, want one for one", sandbox.wrapped, sandbox.cleaned)
			}
		})
	}
}

func TestAStepGetsItsOwnFilesBeforeThoseOfTheSandbox(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	sandbox := &pipeSandbox{t: t}
	result, err := Execute(t.Context(), Options{
		Directory: t.TempDir(), DataDirectory: t.TempDir(), Environment: os.Environ(), ExtraFiles: []*os.File{writer},
		Command: Command{Name: "step", Args: []string{"sh", "-c", "printf own >&3; printf sandbox >&4"}, Timeout: testTimeout},
		Stdout:  &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Sandbox: sandbox,
	})
	if closeErr := writer.Close(); err != nil || closeErr != nil {
		t.Fatalf("result = %+v, %v; close = %v", result, err, closeErr)
	}
	if own, err := io.ReadAll(reader); err != nil || string(own) != "own" || sandbox.written != "started,sandbox" {
		t.Errorf("the step wrote %q to its own file and %q to that of the sandbox: %v", own, sandbox.written, err)
	}
}

func TestEachEndOfGitRunsTheCleanupOfTheSandbox(t *testing.T) {
	directory, _ := gittest.Repository(t)
	tree := shell(t, directory, "git rev-parse HEAD^{tree}")
	for name, call := range map[string]func(ctx context.Context, sandbox Sandbox) error{
		"a command": func(ctx context.Context, sandbox Sandbox) error {
			git := openGit(t, gitWorkspace(t, directory))
			git.sandbox = sandbox
			return git.run(ctx, nil, "rev-parse", "HEAD")
		},
		"a command with an exit code": func(ctx context.Context, sandbox Sandbox) error {
			git := openGit(t, gitWorkspace(t, directory))
			git.sandbox = sandbox
			_, _, err := git.exitCode(ctx, "rev-parse", "HEAD")
			return err
		},
		"a copy of objects": func(ctx context.Context, sandbox Sandbox) error {
			objects := openGenuineObjects(t, directory)
			objects.sandbox, objects.workspace.sandbox = sandbox, sandbox
			return objects.TakeObjects(ctx, []string{tree})
		},
	} {
		t.Run(name, func(t *testing.T) {
			try := func(ctx context.Context, notStarted int) (*pipeSandbox, error) {
				sandbox := &pipeSandbox{t: t, notStarted: notStarted}
				err := call(ctx, sandbox)
				if sandbox.wrapped == 0 || sandbox.cleaned != sandbox.wrapped {
					t.Errorf("without a start of command %d: %d commands had %d cleanups", notStarted, sandbox.wrapped, sandbox.cleaned)
				}
				return sandbox, err
			}
			whole, err := try(t.Context(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if started := strings.Count(whole.written, "started,"); started != whole.wrapped {
				t.Errorf("%d of %d commands started before their cleanup", started, whole.wrapped)
			}
			for number := range whole.wrapped {
				if _, err := try(t.Context(), number+1); err == nil {
					t.Errorf("command %d did not start, and there is no error", number+1)
				}
			}
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := try(cancelled, 0); err == nil {
				t.Error("a cancelled call gives no error")
			}
		})
	}
}
