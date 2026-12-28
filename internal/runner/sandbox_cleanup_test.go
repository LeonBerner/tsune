package runner

import (
	"bytes"
	"cmp"
	"context"
	"errors"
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
	// notStarted and refused are the number of a command, from 1.
	notStarted, refused int
	wrapping            func()
	// before stands in the shell before the command.
	before string
	// limit is how long the cleanup waits for the end of each process.
	limit time.Duration

	mu                      sync.Mutex
	asked, wrapped, cleaned int
	written                 string
}

var errRefused = errors.New("the sandbox refuses the command")

func (s *pipeSandbox) Wrap(command []string, files []*os.File) ([]string, []*os.File, func(), error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	command = append([]string{"/bin/sh", "-c", fmt.Sprintf(`printf started, >&%d; %s exec "$@"`, 3+len(files), s.before), "sh"}, command...)
	s.asked++
	if s.asked == s.refused {
		_, _ = reader.Close(), writer.Close()
		return nil, nil, nil, errRefused
	}
	s.wrapped++
	if s.asked == s.notStarted {
		// No program can start with this argument, not even nice, which macOS puts before a step.
		command = []string{"/nowhere/program\x00"}
	}
	if s.wrapping != nil {
		s.wrapping()
	}
	return command, append(files[:len(files):len(files)], writer), func() {
		_ = writer.Close()
		_ = reader.SetReadDeadline(time.Now().Add(cmp.Or(s.limit, 5*time.Second)))
		body, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			s.t.Errorf("the cleanup ran before the command ended: %v", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cleaned++
		s.written += string(body)
	}, nil
}

func (s *pipeSandbox) WrapStep(_ context.Context, command []string, files []*os.File) ([]string, []*os.File, func(), error) {
	return s.Wrap(command, files)
}

func (s *pipeSandbox) Watch() func(bool) string { return func(bool) string { return "" } }

func TestEachEndOfAStepRunsTheCleanupOfTheSandbox(t *testing.T) {
	for name, test := range map[string]struct {
		script       string
		timeout      time.Duration
		idle         time.Duration
		notStarted   int
		refused      int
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
		"it says nothing for too long":   {script: "sleep 30", idle: 200 * time.Millisecond, want: StateTimedOut},
		"the sandbox refuses it":         {script: "exit 0", refused: 1, want: StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			sandbox := &pipeSandbox{t: t, notStarted: test.notStarted, refused: test.refused}
			if test.cancelBefore {
				sandbox.wrapping = cancel
			}
			if test.cancelAfter > 0 {
				time.AfterFunc(test.cancelAfter, cancel)
			}
			result, _ := Execute(ctx, Options{
				Directory: t.TempDir(), DataDirectory: t.TempDir(), Environment: os.Environ(),
				Command: Command{Name: "step", Args: []string{"sh", "-c", test.script}, Timeout: cmp.Or(test.timeout, testTimeout), IdleTimeout: test.idle},
				Stdout:  &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Sandbox: sandbox,
			})
			if result.State != test.want {
				t.Errorf("state = %s, want %s", result.State, test.want)
			}
			if want := 1 - test.refused; sandbox.wrapped != want || sandbox.cleaned != want {
				t.Errorf("%d commands had %d cleanups, want %d", sandbox.wrapped, sandbox.cleaned, want)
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
			t.Parallel()
			try := func(ctx context.Context, sandbox *pipeSandbox) (*pipeSandbox, error) {
				sandbox.t = t
				err := call(ctx, sandbox)
				if sandbox.asked == 0 || sandbox.cleaned != sandbox.wrapped {
					t.Errorf("not started: %d, refused: %d: %d commands had %d cleanups", sandbox.notStarted, sandbox.refused, sandbox.wrapped, sandbox.cleaned)
				}
				return sandbox, err
			}
			// Each command runs longer than its cleanup waits, so a cleanup before its end is an error.
			whole, err := try(t.Context(), &pipeSandbox{before: "sleep 1;", limit: 500 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			if started := strings.Count(whole.written, "started,"); started != whole.wrapped {
				t.Errorf("%d of %d commands started before their cleanup", started, whole.wrapped)
			}
			for number := range whole.wrapped {
				if _, err := try(t.Context(), &pipeSandbox{notStarted: number + 1}); err == nil {
					t.Errorf("command %d did not start, and there is no error", number+1)
				}
				if _, err := try(t.Context(), &pipeSandbox{refused: number + 1}); err == nil || !strings.Contains(err.Error(), errRefused.Error()) {
					t.Errorf("the sandbox refused command %d, and the error is %v", number+1, err)
				}
			}
			for name, after := range map[string]time.Duration{"before its start": 0, "while it runs": 300 * time.Millisecond} {
				cancelled, cancel := context.WithTimeout(t.Context(), after)
				if _, err := try(cancelled, &pipeSandbox{before: "exec sleep 30;"}); err == nil {
					t.Errorf("a call that is cancelled %s gives no error", name)
				}
				cancel()
			}
		})
	}
}
