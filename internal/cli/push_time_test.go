package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func TestTheTimeOfAPush(t *testing.T) {
	const timeEnv, limit, long, wide = "TSUNE_TEST_PUSH_TIME", 30 * time.Second, 100_000, 10_000
	if os.Getenv(timeEnv) == "" {
		t.Skip("set " + timeEnv + "=1")
	}
	_, remote := pushStep(t)
	history := func(branch, from string, commits, files int) {
		t.Helper()
		var stream strings.Builder
		for commit := range commits {
			fmt.Fprintf(&stream, "commit refs/heads/%s\ncommitter Person <person@example.test> %d +0000\ndata 1\nx\n", branch, 1300000000+commit*300)
			if commit == 0 {
				fmt.Fprintf(&stream, "from %s\n", from)
			}
			for file := range files {
				body := fmt.Sprintf("%s %d %d\n", branch, commit, file)
				fmt.Fprintf(&stream, "M 100644 inline d%d/f%d\ndata %d\n%s\n", (commit+file)%200, (commit+file)%wide, len(body), body)
			}
		}
		command := exec.Command("git", "fast-import", "--quiet")
		command.Stdin = strings.NewReader(stream.String())
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
	}
	setPolicy(t, func(policy *runnerv1.PushGuard) { policy.MaxFiles, policy.MaxBytes = 2*wide, 1<<30 })
	measure := func(name string) {
		t.Helper()
		best := time.Hour
		for range 3 {
			_ = exec.Command("git", "-C", remote, "update-ref", "-d", "refs/heads/tsune/j_1").Run()
			start := time.Now()
			code, stdout, stderr := push(t)
			best = min(best, time.Since(start))
			if code != 0 {
				t.Fatalf("%s: code = %d, stdout = %s, stderr = %s", name, code, stdout, stderr)
			}
		}
		t.Logf("%s: %.2f s", name, best.Seconds())
		if best > limit {
			t.Errorf("%s took %s, over %s", name, best, limit)
		}
	}
	work := func(from string) {
		t.Helper()
		runGitCLI(t, ".", "switch", "--quiet", "--no-track", "--force-create", "tsune/j_1", from)
		commitFile(t, ".", "work.txt", "work\n")
	}
	measure("a small repository")
	runGitCLI(t, ".", "switch", "--quiet", "--detach")

	history("wide", "refs/remotes/origin/main", 1, wide)
	runGitCLI(t, ".", "push", "--quiet", remote, "wide:main")
	runGitCLI(t, ".", "branch", "--quiet", "--force", "tsune/j_1", "wide")
	history("change", "wide", 2, wide)
	work("change")
	measure(fmt.Sprintf("%d changed files in 2 commits", wide))

	work("wide")
	history("newer", "wide", 1, wide)
	runGitCLI(t, ".", "push", "--quiet", remote, "newer:main")
	measure(fmt.Sprintf("a newer base with %d changed files", wide))
	runGitCLI(t, ".", "merge", "--quiet", "--no-ff", "--no-edit", "newer")
	measure(fmt.Sprintf("a merge of a base with %d changed files", wide))

	history("long", "newer", long, 1)
	runGitCLI(t, ".", "push", "--quiet", remote, "long:main")
	for _, behind := range []int{5, long / 2, long - 1000} {
		work(fmt.Sprintf("long~%d", behind))
		measure(fmt.Sprintf("%d commits, and the work is %d behind", long, behind))
	}
}
