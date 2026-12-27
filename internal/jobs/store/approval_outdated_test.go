package jobstore

import (
	"encoding/json"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

func TestAnOutdatedApprovalIsKeptUntilTheNextRerun(t *testing.T) {
	store := openStore(t)
	job := createJob(t, store, "api:outdated")
	failAt(t, store, queueWith(t, store, job.ID, twoGates), "spec")
	rerun := func() {
		t.Helper()
		if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "spec"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		rerun()
		if got := reload(t, store, job.ID); got.Gate != nil {
			t.Fatalf("the gate after a rerun = %+v, want none", got.Gate)
		}
		run := queueWith(t, store, job.ID, twoGates)
		endRun(t, store, record.Completion{RunID: run.ID, Status: runs.Failed}, jobs.Ending{Refused: "Other commits.", ApprovalOutdated: true})
		if got := reload(t, store, job.ID); got.State != jobs.Failed || got.Gate == nil || !got.Gate.Outdated {
			t.Fatalf("the job is %s with the gate %+v, want it failed with an outdated approval", got.State, got.Gate)
		}
	}
}

func TestACheckpointKeepsTheHeadOfTheBranch(t *testing.T) {
	store := openStore(t)
	job := createJob(t, store, "api:branch-head")
	checkpoint := &runnerv1.Checkpoint{FailedStep: "spec", HeadSHA: "abc123"}
	if err := json.Unmarshal([]byte(`{"branch_head":"def456"}`), checkpoint); err != nil {
		t.Fatal(err)
	}
	endRun(t, store, record.Completion{RunID: queueWith(t, store, job.ID, twoGates).ID, Status: runs.Failed, FailedStep: "spec", Checkpoint: checkpoint}, failedWith("step spec failed").Ending)
	_, saved, err := store.LatestCheckpoint(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var fields struct {
		BranchHead string `json:"branch_head"`
	}
	if err := json.Unmarshal(body, &fields); err != nil || fields.BranchHead != "def456" {
		t.Errorf("the store kept the head %q, %v, want def456", fields.BranchHead, err)
	}
}
