package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/jobs"
)

const refsOfTheAgent = `for ref in refs/remotes/origin/main refs/remotes/origin/HEAD; do git update-ref --no-deref "$ref" HEAD; done`

func (s *system) lastWord(t *testing.T, id string) string {
	t.Helper()
	entries, err := s.store.Entries(t.Context(), id)
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries = %+v, err = %v", entries, err)
	}
	return entries[len(entries)-1].Body
}

func TestTheDefaultPipelineChecksWorkWhateverRefsAnAgentWrote(t *testing.T) {
	const declared = "checks:\n  - name: state\n    command: grep -qx safe state.txt\n"
	for _, test := range []struct {
		name, state, steps string
		want               jobs.State
	}{
		{"work that fails a check", "unsafe", "checkout=succeeded implement=succeeded check=failed", jobs.Failed},
		{"work that passes", "safe\\nmore", "checkout=succeeded implement=succeeded check=succeeded publish=succeeded", jobs.Done},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := startWith(t, options{claude: func(output string) string {
				return "#!/bin/sh\ncase \"$*\" in *\"Your step is to fix the repository's failed checks\"*) cat > /dev/null; exit 0;; esac\n" +
					stateClaude("printf '"+test.state+"\\n' > state.txt")(output) + refsOfTheAgent + "\n"
			}})
			seedRepositoryChecks(t, s.remote, declared)
			created := s.createPromptJob(t, "api:refs", "default", "Change the state")
			s.waitForState(t, created.Id, test.want)
			history, err := s.store.RunsOf(t.Context(), created.Id)
			if err != nil || len(history) == 0 {
				t.Fatalf("runs = %+v, err = %v", history, err)
			}
			if got := stepStates(history[0]); !strings.HasPrefix(got, test.steps) {
				t.Errorf("steps = %s, want %s", got, test.steps)
			}
			if merged := len(s.github.Merged()); merged != map[bool]int{true: 1}[test.want == jobs.Done] {
				t.Errorf("%d pull requests merged", merged)
			}
			if test.want == jobs.Failed {
				if last := s.lastWord(t, created.Id); !strings.Contains(last, "1 of 1 repository checks failed: state") {
					t.Errorf("result = %q", last)
				}
				if pushed := git(t, s.remote, "branch", "--list", "tsune/*"); pushed != "" {
					t.Errorf("the forge has %s", pushed)
				}
			}
		})
	}
}

func TestAFormalCheckRunsWhateverRefsAnAgentWrote(t *testing.T) {
	s := startWith(t, options{factory: installFormalVerify, claude: func(output string) string {
		judges := `case "$*" in *"Your step is to judge whether this change is safe to auto-merge"*) ` + refsOfTheAgent + ";; esac\n"
		return "#!/bin/sh\n" + judges + stateClaude("echo unsafe > state.txt")(output)
	}})
	seedFormalCheck(t, s.remote)
	created := s.createPromptJob(t, "api:formal-refs", "formal-verify", "Change the state")
	s.waitForState(t, created.Id, jobs.PRReady)
	history, err := s.store.RunsOf(t.Context(), created.Id)
	if err != nil || len(history) != 2 || history[1].Report == nil {
		t.Fatalf("runs = %+v, err = %v", history, err)
	}
	if summary := history[1].Report.Summary; !strings.HasPrefix(summary, "Left open: formal check state failed") || len(s.github.Merged()) != 0 {
		t.Errorf("summary = %q, merged = %v", summary, s.github.Merged())
	}
}

func TestAStepThatOnlyPushesFailsWithNoWork(t *testing.T) {
	for _, test := range []struct {
		name, work, steps, says string
		want                    jobs.State
	}{
		{"no work", ":", "checkout=succeeded work=succeeded push=failed", "the branch has no work beyond origin/HEAD, so there is nothing to push", jobs.Failed},
		{"work", "git commit -q --allow-empty -m Work", "checkout=succeeded work=succeeded push=succeeded", "", jobs.Done},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := startWith(t, options{factory: func(t *testing.T, directory string) {
				writeFile(t, filepath.Join(directory, "pipelines", "plain.yaml"), "description: Push.\nsteps:\n  - name: checkout\n    run: checkout.sh\n  - name: work\n    run: '"+test.work+"'\n  - name: push\n    run: tsune push\n", 0o600)
			}})
			created := s.createPromptJob(t, "api:plain", "plain", "Push")
			s.waitForState(t, created.Id, test.want)
			history, err := s.store.RunsOf(t.Context(), created.Id)
			if err != nil || len(history) != 1 || stepStates(history[0]) != test.steps {
				t.Fatalf("runs = %+v, err = %v, want the steps %s", history, err, test.steps)
			}
			if last := s.lastWord(t, created.Id); !strings.Contains(last, test.says) {
				t.Errorf("result = %q, want %q", last, test.says)
			}
			if pushed := git(t, s.remote, "branch", "--list", "tsune/*") != ""; pushed != (test.want == jobs.Done) {
				t.Errorf("pushed = %v", pushed)
			}
		})
	}
}

func TestTheMergeGateReadsTheWorkWhateverRefsAReviewerWrote(t *testing.T) {
	const judged = `git diff --name-only "${TSUNE_BASE_REF:-refs/remotes/origin/HEAD}...HEAD" > `
	s := startWith(t, options{
		factory: func(t *testing.T, directory string) {
			addPlaybooks(t, directory)
			body, err := os.ReadFile(filepath.Join("..", "..", "examples", "pipelines", "cross-model-review.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			one := strings.NewReplacer("    harness: codex\n", "", "    model: gpt-5-codex\n", "").Replace(string(body))
			writeFile(t, filepath.Join(directory, "pipelines", "cross-model-review.yaml"), one, 0o600)
		},
		claude: func(output string) string {
			return "#!/bin/sh\ncase \"$*\" in\n*\"Your step is to review the change\"*) " + refsOfTheAgent + ";;\n" +
				"*\"Your step is to judge whether this change is safe to auto-merge\"*) " + judged + output + "/judged;;\nesac\n" +
				stateClaude("echo more >> state.txt")(output)
		},
	})
	created := s.createPromptJob(t, "api:reviewer-refs", "cross-model-review", "Change the state")
	s.waitForState(t, created.Id, jobs.Done)
	if judged := s.read(t, "judged"); strings.TrimSpace(judged) != "state.txt" || len(s.github.Merged()) != 1 {
		t.Errorf("the judge saw %q, merged = %v", judged, s.github.Merged())
	}
}
