package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestAPushWithNoAnswerFromTheForgeEndsAndKeepsTheWork(t *testing.T) {
	limit := forgeTimeout
	forgeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { forgeTimeout = limit })
	for name, test := range map[string]struct {
		fetch func(ctx context.Context) (string, error)
		want  string
	}{
		"no answer": {func(ctx context.Context) (string, error) {
			<-ctx.Done()
			return "", errors.New("signal: killed")
		}, "pushed nothing, because the forge did not give the base branch origin/main in 50ms"},
		"a refusal": {func(context.Context) (string, error) {
			return "", errors.New("fatal: couldn't find remote ref refs/heads/main\nmore")
		}, "pushed nothing, because the forge did not give the base branch origin/main: fatal: couldn't find remote ref refs/heads/main"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := guardRepo(t)
			commitFiles(t, repo, map[string]string{"notes.txt": "changed\n"})
			pushed, control, _, err := pushRepo(t, repo, func(options *PushOptions) {
				options.Base, options.FetchBase = "refs/remotes/origin/main", test.fetch
			})
			if err == nil || err.Error() != test.want || pushed {
				t.Errorf("pushed = %v, err = %v, want %q", pushed, err, test.want)
			}
			if patch := readFile(t, control, contract.PatchFile); !strings.Contains(patch, "+changed") {
				t.Errorf("patch = %q", patch)
			}
		})
	}
}

func TestACommitIsNotNewOnlyWhenABranchOfTheForgeHasIt(t *testing.T) {
	const finding = "adds what looks like a GitHub token at dev.env:1 in commit "
	for name, test := range map[string]struct {
		moves func(t *testing.T, repo, leak string)
		held  bool
	}{
		"a branch of the forge": {func(t *testing.T, repo, leak string) {
			run(t, repo, "push", "--quiet", "origin", leak+":refs/heads/other")
		}, false},
		"a branch of the forge that no ref of the workspace has": {func(t *testing.T, repo, leak string) {
			run(t, repo, "push", "--quiet", "origin", leak+":refs/heads/other")
			run(t, repo, "update-ref", "-d", "refs/remotes/origin/other")
			if refs := run(t, repo, "for-each-ref", "--points-at", leak); refs != "" {
				t.Fatalf("the workspace has %s", refs)
			}
		}, false},
		"a branch that moved on before the job fetched it": {func(t *testing.T, repo, leak string) {
			later := run(t, repo, "commit-tree", "-p", leak, "-m", "Later", leak+"^{tree}")
			run(t, repo, "push", "--quiet", "origin", later+":refs/heads/other")
			run(t, repo, "fetch", "--quiet", "origin")
		}, false},
		"a branch of the forge with a commit that the workspace does not have": {func(t *testing.T, repo, _ string) {
			person := filepath.Join(t.TempDir(), "person")
			run(t, repo, "clone", "--quiet", run(t, repo, "remote", "get-url", "origin"), person)
			run(t, person, "switch", "--quiet", "-c", "other")
			commitFiles(t, person, map[string]string{"person.txt": "person\n"})
			run(t, person, "push", "--quiet", "origin", "other")
		}, true},
		"a ref that only the workspace has": {func(t *testing.T, repo, _ string) {
			run(t, repo, "update-ref", "refs/remotes/origin/other", "HEAD")
		}, true},
		"a ref that is not where the forge has it": {func(t *testing.T, repo, _ string) {
			run(t, repo, "push", "--quiet", "origin", "main:refs/heads/other")
			run(t, repo, "update-ref", "refs/remotes/origin/other", "HEAD")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			repo, leak := repoWithRemovedToken(t)
			test.moves(t, repo, leak)
			var want []string
			if test.held {
				want = []string{finding + shortSHA(leak)}
			}
			wantFindings(t, findings(t, guardOf(repo, nil)), want...)
		})
	}
}

func repoWithRemovedToken(t *testing.T) (repo, leak string) {
	t.Helper()
	repo = guardRepo(t)
	commitFiles(t, repo, map[string]string{"dev.env": leakedToken + "\n"})
	leak = run(t, repo, "rev-parse", "HEAD")
	run(t, repo, "rm", "--quiet", "dev.env")
	run(t, repo, "commit", "--quiet", "-m", "Undo")
	return repo, leak
}

func TestAForgeWithManyBranchesStopsNoPush(t *testing.T) {
	const branches = 30000
	repo, leak := repoWithRemovedToken(t)
	origin := run(t, repo, "remote", "get-url", "origin")
	var history strings.Builder
	for index := range branches {
		fmt.Fprintf(&history, "commit refs/heads/many\nmark :%d\ncommitter Person <person@example.test> %d +0000\ndata 0\n", index+1, 1700000000+index)
	}
	for _, place := range []struct{ directory, refs string }{{origin, "refs/heads/"}, {repo, "refs/remotes/origin/"}} {
		marks := filepath.Join(t.TempDir(), "marks")
		command := exec.Command("git", "-C", place.directory, "fast-import", "--quiet", "--export-marks="+marks)
		command.Stdin = strings.NewReader(history.String())
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		run(t, place.directory, "update-ref", "-d", "refs/heads/many")
		run(t, place.directory, "pack-refs", "--all")
		commits, err := os.ReadFile(marks)
		if err != nil {
			t.Fatal(err)
		}
		packed := strings.Split(strings.TrimSpace(run(t, place.directory, "for-each-ref", "--format=%(objectname) %(refname)")), "\n")
		for line := range strings.Lines(string(commits)) {
			mark, commit, _ := strings.Cut(strings.TrimSpace(line), " ")
			packed = append(packed, commit+" "+place.refs+"many/"+strings.TrimPrefix(mark, ":"))
		}
		gitDirectory := run(t, place.directory, "rev-parse", "--absolute-git-dir")
		if err := os.WriteFile(filepath.Join(gitDirectory, "packed-refs"), []byte(strings.Join(packed, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if count := strings.Count(run(t, repo, "ls-remote", "--heads", "origin", "refs/heads/many/*"), "\n") + 1; count != branches {
		t.Fatalf("the forge has %d branches, want %d", count, branches)
	}
	wantFindings(t, findings(t, guardOf(repo, nil)), "adds what looks like a GitHub token at dev.env:1 in commit "+shortSHA(leak))
}
