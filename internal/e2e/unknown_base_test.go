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
	changed := filepath.Join(t.TempDir(), "changed")
	pipeline := strings.Replace(ownBranchPipeline, "git clone --quiet --single-branch", fmt.Sprintf(`git clone --quiet $(test -e '%s' || echo --single-branch)`, changed), 1)
	s := startWith(t, options{factory: func(t *testing.T, directory string) {
		writeFile(t, filepath.Join(directory, "pipelines", "default.yaml"), pipeline, 0o600)
	}})
	id := s.startJob(t, "unknown-base", "default").ID
	branch := s.waitForState(t, id, jobs.Waiting).Branch()
	theirs := s.personPushes(t, "main", branch)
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
	if err := approve(); err == nil {
		t.Fatal("the approval counts")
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
	s.waitForState(t, id, jobs.PRReady)
	if on := git(t, s.remote, "rev-parse", "refs/heads/"+branch); on != saved.HeadSHA {
		t.Errorf("the branch is at %s, want the commit %s that the gate showed", on, saved.HeadSHA)
	}
}
