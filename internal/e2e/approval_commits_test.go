package e2e

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/identity"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/runs"
)

const mergingPipeline = `description: Test.
timeout: 5m
steps:
  - name: checkout
    run: checkout.sh
  - name: implement
    run: |
      echo work >> work.txt; git add .; git commit --quiet -m Work
      if git rev-parse --quiet --verify "origin/$TSUNE_BRANCH"; then git merge --no-edit "origin/$TSUNE_BRANCH"; fi
  - name: share
    run: if [ -z "$(git ls-remote origin "refs/heads/$TSUNE_BRANCH")" ]; then tsune push; fi
  - name: look
    gate:
      message: Go on?
      send_back_to: implement
  - name: publish
    run: |
      echo Work > "$TSUNE_DIR/pr-body.md"
      tsune push
      tsune pr open --title Work --body-file "$TSUNE_DIR/pr-body.md"
`

func (s *system) commitsAtGate(t *testing.T, id string, run int) []string {
	t.Helper()
	eventually(t, "the gate", func() bool {
		history, err := s.store.RunsOf(t.Context(), id)
		return err == nil && len(history) == run && history[run-1].Status == runs.Waiting
	})
	s.waitForState(t, id, jobs.Waiting)
	response, err := s.jobClient().GetGateChange(t.Context(), withToken(connect.NewRequest(&tsunev1.GetGateChangeRequest{JobId: id}), s.token))
	if err != nil {
		t.Fatal(err)
	}
	var commits []string
	for _, commit := range response.Msg.Commits {
		commits = append(commits, commit.Sha)
	}
	return commits
}

func TestAJobMergesTheCommitsOfAPersonAndPushesWhatItsGateShowed(t *testing.T) {
	s := startWith(t, options{factory: func(t *testing.T, directory string) {
		writeFile(t, filepath.Join(directory, "pipelines", "default.yaml"), mergingPipeline, 0o600)
	}})
	ana, err := s.people.ResolveGitHubLogin(t.Context(), identity.GitHubProfile{ID: "11", Login: "ana", PrimaryEmail: "ana@personal.example.test", VerifiedEmails: []string{"ana@personal.example.test"}}, "github-id:11", "")
	if err != nil {
		t.Fatal(err)
	}
	s.github.SetAccount(11, "ana")
	id := s.startFromTheWebApp(t, ana.User, "owner/repo")
	branch := s.waitForState(t, id, jobs.Waiting).Branch()
	approve := func() error {
		_, err := s.jobClient().ApproveGate(t.Context(), withToken(connect.NewRequest(&tsunev1.ApproveGateRequest{JobId: id}), s.token))
		return err
	}
	s.commitsAtGate(t, id, 1)

	person := t.TempDir()
	git(t, person, "clone", "--quiet", "--branch", branch, s.remote, ".")
	writeFile(t, filepath.Join(person, "person.txt"), "a person\n", 0o644)
	git(t, person, "add", ".")
	git(t, person, "commit", "--quiet", "-m", "A person")
	git(t, person, "push", "--quiet", "origin", branch)
	theirs := git(t, person, "rev-parse", "HEAD")
	if err := approve(); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "origin/"+branch) {
		t.Fatalf("approval = %v, want it refused with the way out", err)
	}

	if _, err := s.jobClient().SendBackGate(t.Context(), withToken(connect.NewRequest(&tsunev1.SendBackGateRequest{JobId: id, Message: "Merge the branch."}), s.token)); err != nil {
		t.Fatal(err)
	}
	if shown := s.commitsAtGate(t, id, 2); !slices.Contains(shown, theirs) {
		t.Fatalf("the gate shows %v, want the commit %s of the person", shown, theirs)
	}
	_, saved, err := s.store.LatestCheckpoint(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := approve(); err != nil {
		t.Fatal(err)
	}
	job := s.waitForState(t, id, jobs.PRReady)
	if on := git(t, s.remote, "rev-parse", branch); on != saved.HeadSHA {
		t.Errorf("the branch is at %s, want the commit %s that the gate showed", on, saved.HeadSHA)
	}
	if body := s.github.PRBody(job.PRNumber); !strings.Contains(body, "Started by @ana") {
		t.Errorf("body = %q, want it to name who started the job", body)
	}
}
