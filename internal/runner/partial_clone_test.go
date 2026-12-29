package runner

import (
	"os"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func partialWorkspace(t *testing.T, origin, script string) Workspace {
	t.Helper()
	directory := gittest.PartialClone(t, origin)
	if output, err := gittest.Shell(t, directory, script); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return Workspace{Directory: directory, Control: t.TempDir(), Environment: append(os.Environ(), "HOME="+t.TempDir())}
}

func TestAPartialCloneGoesThroughAGate(t *testing.T) {
	for name, change := range map[string]string{
		"a changed file":              `echo changed > README.md; git commit -qam Change; echo more >> README.md`,
		"a removed file, never read":  `git sparse-checkout set --no-cone /README.md; git rm -q --sparse later.txt; git commit -qm Remove`,
		"work on a base that it left": `git fetch -q; git reset -q --soft HEAD~1; git commit -qm Squash`,
	} {
		t.Run(name, func(t *testing.T) {
			_, origin := gittest.Repository(t)
			later := t.TempDir()
			advance := func(script string) {
				t.Helper()
				if output, err := gittest.Shell(t, later, script, "ORIGIN="+origin); err != nil {
					t.Fatalf("%v\n%s", err, output)
				}
			}
			advance(`git clone -q "$ORIGIN" .; echo later > later.txt; git add .; git commit -qm Later; git push -q origin main`)
			first := partialWorkspace(t, origin, `git switch -qc tsune/j_1; `+change)
			checkpoint, err := captureCheckpoint(first, "", "main", "approve")
			if err != nil {
				t.Fatalf("the gate did not take the work: %v", err)
			}
			advance(`echo newer > README.md; echo newer > later.txt; git commit -qam Newer; git push -q origin main`)
			next := partialWorkspace(t, origin, `git switch -qc tsune/j_1`)
			if err := restoreCheckpoint(t.Context(), next, checkpoint, "", nil); err != nil {
				t.Fatalf("the next run did not get the work: %v", err)
			}
			state := `git rev-parse 'HEAD^{tree}'; git status --porcelain; cat README.md`
			want, err := gittest.Shell(t, first.Directory, state)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := gittest.Shell(t, next.Directory, state); err != nil || got != want {
				t.Errorf("the next run has\n%s\nwant\n%s\nerr = %v", got, want, err)
			}
		})
	}
}

func TestAPartialCloneIsACleanWarmWorkspace(t *testing.T) {
	_, origin := gittest.Repository(t)
	workspace := partialWorkspace(t, origin, `git sparse-checkout set --no-cone /none`)
	cloner := WarmCloner{Environment: workspace.Environment}
	if problem := cloner.check(t.Context(), workspace.Directory, true, nil); problem != "" {
		t.Errorf("problem = %q", problem)
	}
	if output, err := gittest.Shell(t, workspace.Directory, `git sparse-checkout disable; echo changed > README.md`); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if problem := cloner.check(t.Context(), workspace.Directory, true, nil); !strings.Contains(problem, "README.md") {
		t.Errorf("problem = %q, want the changed file", problem)
	}
}
