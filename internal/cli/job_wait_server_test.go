package cli

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

type linesOfAWait struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *linesOfAWait) Write(text []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(text)
}

func (l *linesOfAWait) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

type waitInBackground struct {
	stdout, stderr linesOfAWait
	ended          chan int
}

func startWait(t *testing.T, plane *planetest.Plane, job string, more ...string) *waitInBackground {
	t.Helper()
	w := &waitInBackground{ended: make(chan int, 1)}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	args := append([]string{"job", "wait", job, "--url", plane.URL, "--token", plane.Operator.Token}, more...)
	go func() { w.ended <- Execute(ctx, args, strings.NewReader(""), &w.stdout, &w.stderr, "test") }()
	t.Cleanup(func() {
		cancel()
		w.end()
	})
	return w
}

func (w *waitInBackground) end() int {
	code := <-w.ended
	w.ended <- code
	return code
}

func (w *waitInBackground) says(t *testing.T, line string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(w.stderr.String(), line+"\n"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) || len(w.ended) > 0 {
			t.Fatalf("stderr = %q, want the line %q", w.stderr.String(), line)
		}
	}
}

func TestAScriptWaitsForAGateApprovesItAndWaitsForTheEndOnARealControlPlane(t *testing.T) {
	plane, _ := realPlane(t)
	runner := plane.NewRunner(t, "runner-1")
	job := startIn(t, plane, planetest.Repository).Id

	first := startWait(t, plane, job[:12])
	taken := runner.Next(t)
	runner.SendEvents(t, taken.RunID, runnerEvent(1, runnerv1.RunEvent{Type: "step.started", Message: "name=work"}))
	first.says(t, job+": running step work")
	runner.Complete(t, taken.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve", Checkpoint: &runnerv1.Checkpoint{FailedStep: "approve", HeadSHA: judgedCommit}})
	if code, said := first.end(), first.stdout.String(); code != 8 || !strings.HasPrefix(said, job+": waiting") || !strings.Contains(said, "Is it good?") {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q; want 8 and what the gate asks", code, said, first.stderr.String())
	}

	planetest.Must(t, plane.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job, RunId: taken.RunID})
	second := startWait(t, plane, job, "--json", "--timeout", "20s")
	resumed := runner.Next(t)
	runner.SendEvents(t, resumed.RunID, runnerEvent(1, runnerv1.RunEvent{Type: "step.started", Message: "name=publish"}))
	second.says(t, job+": running step publish")
	runner.Complete(t, resumed.RunID, planetest.Succeeded("Published."))
	if code := second.end(); code != 0 {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q; want 0", code, second.stdout.String(), second.stderr.String())
	}
	requireMessage(t, second.stdout.String(), plane.Job(t, job))
}
