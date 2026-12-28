package ship

import (
	"reflect"
	"strings"
	"testing"
)

const approvedGate = "look-first"

func behindGate(t *testing.T, options *PushOptions) {
	t.Helper()
	field := reflect.ValueOf(options).Elem().FieldByName("ApprovedGate")
	if !field.IsValid() {
		t.Fatal("PushOptions has no ApprovedGate, the first gate before the step")
	}
	field.SetString(approvedGate)
}

func TestAPushBehindAGateDoesNotRebaseOntoABranchThatMoved(t *testing.T) {
	for name, fetched := range map[string]bool{"after the checkout": false, "before the checkout": true} {
		t.Run(name, func(t *testing.T) {
			repo, person := movedBranch(t)
			theirs := personPushes(t, person, map[string]string{"person.txt": "a person\n"})
			if fetched {
				run(t, repo, "fetch", "--quiet", "origin")
			}
			approved := run(t, repo, "rev-parse", "HEAD")
			push := pushMoved(t, repo, func(options *PushOptions) {
				options.Starter = ana
				behindGate(t, options)
			})
			if push.err == nil || !strings.Contains(push.err.Error(), approvedGate) {
				t.Errorf("err = %v, want it to name gate %s", push.err, approvedGate)
			}
			if push.count("rebase") != 0 || !strings.Contains(push.patch, "+the job") {
				t.Errorf("calls = %v, patch = %q, want no rebase and the change saved", push.calls, push.patch)
			}
			if head := run(t, repo, "rev-parse", "HEAD"); head != approved {
				t.Errorf("HEAD = %s, want the approved commit %s", head, approved)
			}
			if on := run(t, repo, "ls-remote", "origin", "refs/heads/tsune/j_1"); !strings.HasPrefix(on, theirs) {
				t.Errorf("origin has %q, want the person's %s", on, theirs)
			}
		})
	}
}

func TestAPushBehindAGateSendsTheApprovedCommits(t *testing.T) {
	repo, _ := movedBranch(t)
	approved := run(t, repo, "rev-parse", "HEAD")
	push := pushMoved(t, repo, func(options *PushOptions) {
		options.Starter = ana
		behindGate(t, options)
	})
	if on := run(t, repo, "ls-remote", "origin", "refs/heads/tsune/j_1"); push.err != nil || !strings.HasPrefix(on, approved) {
		t.Fatalf("err = %v, origin has %q, want %s\n%s", push.err, on, approved, push.log)
	}
}
