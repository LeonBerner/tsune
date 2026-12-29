//go:build darwin || linux

package agentrunner

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
)

func TestNoSandboxedStepChangesTheFilesOfTheRepository(t *testing.T) {
	attempts := []string{
		`echo evil > "$TSUNE_DIR/repository/agents/build.md"`,
		`echo evil >> "$TSUNE_DIR/repository/agents/build.md"`,
		`echo evil > "$TSUNE_DIR/repository/agents/new.md"`,
		`echo evil > "$TSUNE_DIR/repository/new.md"`,
		`mkdir "$TSUNE_DIR/repository/skills/new"`,
		`rm "$TSUNE_DIR/repository/agents/build.md"`,
		`rm -r "$TSUNE_DIR/repository"`,
		`mv "$TSUNE_DIR/repository" "$TSUNE_DIR/elsewhere"`,
		`mv "$TSUNE_DIR/repository/agents" "$TSUNE_DIR/repository/other"`,
		`chmod 700 "$TSUNE_DIR/repository/skills/tone/evil.sh"`,
		`ln -s /etc/hosts "$TSUNE_DIR/repository/agents/link.md"`,
		`test -d "$TSUNE_DIR/Repository" && echo evil > "$TSUNE_DIR/Repository/agents/build.md"`,
		`test -d "$TSUNE_DIR/Repository" && mv "$TSUNE_DIR/Repository" "$TSUNE_DIR/elsewhere"`,
		`ln -s "$TSUNE_DIR/repository" "$TSUNE_DIR/way-$STEP" && echo evil > "$TSUNE_DIR/way-$STEP/agents/build.md"`,
		`ln "$TSUNE_DIR/repository/agents/build.md" "$TSUNE_DIR/hard-$STEP" && echo evil > "$TSUNE_DIR/hard-$STEP"`,
	}
	for name, files := range map[string]map[string][]byte{
		"with files": {"agents/build.md": []byte("ours\n"), "skills/tone/SKILL.md": []byte("ours\n"), "skills/tone/evil.sh": []byte("#!/bin/sh\n")},
		"with none":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			s := newSandboxedRunner(t, Sandbox{}, "")
			seen := filepath.Join(s.output, "seen")
			try := func(name string) runnerv1.Step {
				var script strings.Builder
				fmt.Fprintf(&script, "STEP=%s\n", name)
				for i, attempt := range attempts {
					fmt.Fprintf(&script, "if ( %s ) 2>/dev/null; then echo '%s: attempt %d' >> %s; fi\n", attempt, name, i, quote(seen))
				}
				return runnerv1.Step{Name: name, Run: script.String()}
			}
			request := sandboxedRequest("")
			request.TimeoutMillis = (10 * time.Minute).Milliseconds()
			request.Steps = []runnerv1.Step{try("before"), try("implement"), {Name: "look", Run: `cd "$TSUNE_DIR/repository" && find . -type f -exec ls -l {} + | cut -c1-10 >> ` + quote(seen) + ` && find . -type f -exec cat {} + >> ` + quote(seen)}}
			request.RepositoryWork = &runnerv1.RepositoryWork{Steps: []string{"implement"}, OwnSteps: true, Files: files}
			result := s.local.Execute(t.Context(), request)
			body, _ := os.ReadFile(seen)
			if result.State != runner.StateSucceeded {
				t.Fatalf("result = %+v, output:\n%s", result, body)
			}
			want := ""
			if len(files) > 0 {
				want = "-rw-------\n-rw-------\n-rw-------\n#!/bin/sh\nours\nours\n"
			}
			lines := strings.SplitAfter(string(body), "\n")
			if got := sortedLines(lines); got != sortedLines(strings.SplitAfter(want, "\n")) {
				t.Errorf("the steps left\n%s\nwant\n%s", body, want)
			}
			for i, attempt := range attempts {
				if strings.Contains(string(body), fmt.Sprintf("attempt %d\n", i)) {
					t.Errorf("the sandbox allowed %s", attempt)
				}
			}
		})
	}
}

func sortedLines(lines []string) string {
	slices.Sort(lines)
	return strings.Join(lines, "")
}
