package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
)

func TestAJobGoesOnAfterItsCheckoutAlsoFetchesTheBaseBranch(t *testing.T) {
	for _, trunk := range []string{"main", "trunk"} {
		t.Run(trunk, func(t *testing.T) { goesOnAfterItsCheckoutAlsoFetches(t, trunk) })
	}
}

func goesOnAfterItsCheckoutAlsoFetches(t *testing.T, trunk string) {
	t.Helper()
	changed := filepath.Join(t.TempDir(), "changed")
	pipeline := strings.Replace(ownBranchPipeline, "      fi\n", fmt.Sprintf(`      fi
      if [ -e '%s' ]; then
        git fetch --quiet origin "+refs/heads/%s:refs/remotes/origin/%s"
        git remote set-head origin --auto
      fi
`, changed, trunk, trunk), 1)
	s := startWith(t, options{factory: func(t *testing.T, directory string) {
		writeFile(t, filepath.Join(directory, "pipelines", "default.yaml"), pipeline, 0o600)
	}})
	git(t, s.remote, "branch", "--force", trunk, "main")
	git(t, s.remote, "symbolic-ref", "HEAD", "refs/heads/"+trunk)
	if trunk != "main" {
		git(t, s.remote, "branch", "-D", "main")
	}
	s.github.SetRepository(map[string]any{"default_branch": trunk, "permissions": map[string]bool{"admin": true}})
	id := s.startJob(t, "unknown-base", "default").ID
	branch := s.waitForState(t, id, jobs.Waiting).Branch()
	theirs := s.personPushes(t, trunk, branch)
	sendBack := func() {
		t.Helper()
		if _, err := s.jobClient().SendBackGate(t.Context(), withToken(connect.NewRequest(&tsunev1.SendBackGateRequest{JobId: id, Message: "Again."}), s.token)); err != nil {
			t.Fatal(err)
		}
	}
	approve := func() error {
		_, err := s.jobClient().ApproveGate(t.Context(), withToken(connect.NewRequest(&tsunev1.ApproveGateRequest{JobId: id}), s.token))
		return err
	}
	sendBack()
	s.commitsAtGate(t, id, 2)
	if err := approve(); err == nil || !strings.Contains(err.Error(), "git remote set-head origin --auto") {
		t.Fatalf("approval = %v, want it refused with the way out", err)
	}
	if err := os.WriteFile(changed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sendBack()
	shown := s.commitsAtGate(t, id, 3)
	if !slices.Contains(shown, theirs) {
		t.Fatalf("the gate shows %v, want the commit %s of the person", shown, theirs)
	}
	_, saved, err := s.store.LatestCheckpoint(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := approve(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the commit that the gate showed on the forge", func() bool {
		return git(t, s.remote, "rev-parse", "refs/heads/"+branch) == saved.HeadSHA
	})
	// The fake forge knows only pull requests into main.
	if trunk == "main" {
		s.waitForState(t, id, jobs.PRReady)
	}
}

func TestAnApprovalDoesNotCountAfterTheBranchLeftTheForge(t *testing.T) {
	s := startWith(t, options{factory: func(t *testing.T, directory string) {
		writeFile(t, filepath.Join(directory, "pipelines", "default.yaml"), ownBranchPipeline, 0o600)
	}})
	id := s.startJob(t, "own-branch", "default").ID
	branch := s.waitForState(t, id, jobs.Waiting).Branch()
	theirs := s.personPushes(t, "main", branch)
	if _, err := s.jobClient().SendBackGate(t.Context(), withToken(connect.NewRequest(&tsunev1.SendBackGateRequest{JobId: id, Message: "Again."}), s.token)); err != nil {
		t.Fatal(err)
	}
	if shown := s.commitsAtGate(t, id, 2); slices.Contains(shown, theirs) {
		t.Fatalf("the gate shows the commit %s, so this test checks nothing", theirs)
	}
	git(t, s.remote, "update-ref", "-d", "refs/heads/"+branch)
	_, err := s.jobClient().ApproveGate(t.Context(), withToken(connect.NewRequest(&tsunev1.ApproveGateRequest{JobId: id}), s.token))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "base branch") {
		t.Fatalf("approval = %v, want it refused with the way out", err)
	}
}
