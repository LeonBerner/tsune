package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const foreign = "f0e1d2c3b4a5f0e1d2c3b4a5f0e1d2c3b4a5f0e1"

func branchAt(e *engine.Engine, job record.Job, commit string) {
	fakeForge(e).SetCommit(job.Repo, commit, nil)
	fakeForge(e).SetBranch(job.Repo, job.Branch(), commit)
}

func checkpointOf(t *testing.T, step, head, branchHead string, commits ...string) *runnerv1.Checkpoint {
	t.Helper()
	checkpoint := &runnerv1.Checkpoint{FailedStep: step, HeadSHA: head, Patch: []byte(strings.Join(commits, ""))}
	if head != "" {
		checkpoint.BaseRef = "origin/main"
	}
	setField(t, checkpoint, "branch_head", branchHead)
	return checkpoint
}

func changeEndedAt(t *testing.T, head string) *runnerv1.Change {
	t.Helper()
	change := &runnerv1.Change{BaseSHA: strings.Repeat("1", 40)}
	setField(t, change, "head_sha", head)
	return change
}

func setField(t *testing.T, message any, name, value string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{name: value})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, message); err != nil {
		t.Fatal(err)
	}
}

func approvalOf(t *testing.T, e *engine.Engine, job record.Job) error {
	t.Helper()
	_, err := e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
	return err
}

func TestAnApprovalCountsOnlyForTheCommitsThatTheGateShowed(t *testing.T) {
	first, last := strings.Repeat("a", 40), strings.Repeat("b", 40)
	commits := []string{
		contract.SaveCommit(first, "tree 1\n\nThe first one\n", ""),
		contract.SaveCommit(last, "tree 2\n\nThe last one, after "+foreign+"\n\nFrom "+foreign+" Mon Sep 17 00:00:00 2001\n", ""),
	}
	for name, test := range map[string]struct {
		branch string
		saved  *runnerv1.Checkpoint
		counts bool
	}{
		"no branch on the forge":               {"", checkpointOf(t, "g1", last, "", commits...), true},
		"the last commit":                      {last, checkpointOf(t, "g1", last, "", commits...), true},
		"an earlier commit":                    {first, checkpointOf(t, "g1", last, "", commits...), true},
		"the branch that the work has":         {"base", checkpointOf(t, "g1", last, "base", commits...), true},
		"another commit":                       {foreign, checkpointOf(t, "g1", last, "base", commits...), false},
		"a branch that the work does not have": {"base", checkpointOf(t, "g1", last, "", commits...), false},
		"a workspace with no repository":       {foreign, checkpointOf(t, "g1", "", ""), false},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := jobWithGates(t, gated(bothGates))
			complete(t, e, startsAt(t, e, "").RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: test.saved})
			if test.branch != "" {
				branchAt(e, job, test.branch)
			}
			err := approvalOf(t, e, job)
			if test.counts {
				if err != nil {
					t.Fatal(err)
				}
				startsAt(t, e, "build")
				return
			}
			if err == nil {
				t.Fatal("the approval counts")
			}
			if got := reloaded(t, e, job); got.State != jobs.Waiting {
				t.Errorf("the job is %s, want it to wait", got.State)
			}
		})
	}
}

func TestAnApprovalReadsTheBranchByItsFullName(t *testing.T) {
	for name, tagged := range map[string]string{"a commit": "saved", "a file": "file"} {
		t.Run(name, func(t *testing.T) {
			e, job := jobWithGates(t, gated(bothGates))
			complete(t, e, startsAt(t, e, "").RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: checkpointOf(t, "g1", "saved", "")})
			fakeForge(e).SetCommit(job.Repo, "saved", nil)
			branchAt(e, job, foreign)
			fakeForge(e).SetTag(job.Repo, job.Branch(), tagged)
			if err := approvalOf(t, e, job); err == nil {
				t.Error("the approval counts")
			}
			branchAt(e, job, "saved")
			approve(t, e, job)
		})
	}
}

func TestAnApprovalOfACommitOnTheForgeNeedsTheBaseBranch(t *testing.T) {
	saved := checkpointOf(t, "g1", foreign, foreign)
	saved.BaseRef = ""
	e, job := jobWithGates(t, gated(bothGates))
	complete(t, e, startsAt(t, e, "").RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: saved})
	branchAt(e, job, foreign)
	if err := approvalOf(t, e, job); err == nil || !strings.Contains(err.Error(), "base branch") || !strings.Contains(err.Error(), "checkout") {
		t.Errorf("err = %v, want it to ask for the base branch in checkout", err)
	}
	if got := reloaded(t, e, job); got.State != jobs.Waiting {
		t.Fatalf("the job is %s, want it to wait", got.State)
	}
	fakeForge(e).SetBranch(job.Repo, job.Branch(), "")
	approve(t, e, job)
	startsAt(t, e, "build")
}

func TestARefusedApprovalNamesOnlyTheWaysThatWork(t *testing.T) {
	for name, test := range map[string]struct {
		shape     gateShape
		gate      string
		sendsBack bool
		from      string
	}{
		"no step to send back to":          {gated(bothGates), "g1", false, ""},
		"a step with no gate before it":    {gateShape{steps: bothGates, sendBack: map[string]string{"g2": "spec"}}, "g2", true, ""},
		"a step that has a gate before it": {gateShape{steps: bothGates, sendBack: map[string]string{"g2": "build"}}, "g2", false, "g1"},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := waitingAt(t, test.shape, test.gate)
			branchAt(e, job, foreign)
			err := approvalOf(t, e, job)
			if err == nil {
				t.Fatal("the approval counts")
			}
			if !strings.Contains(err.Error(), job.Branch()) {
				t.Errorf("err = %v, want it to name the branch", err)
			}
			if got := strings.Contains(err.Error(), "origin/"+job.Branch()); got != test.sendsBack {
				t.Errorf("err = %v, want it to ask for a merge after Send back: %v", err, test.sendsBack)
			}
			if test.from != "" && !strings.Contains(err.Error(), `"`+test.from+`"`) {
				t.Errorf("err = %v, want it to name gate %s", err, test.from)
			}
			branchAt(e, job, savedHead(t, e, job))
			approve(t, e, job)
		})
	}
}

func savedHead(t *testing.T, e *engine.Engine, job record.Job) string {
	t.Helper()
	_, checkpoint := savedChange(t, e, job)
	return checkpoint.HeadSHA
}

func TestAnApprovalOfAJobThatMovedOnIsStale(t *testing.T) {
	e, job := waitingAt(t, gated(bothGates), "g1")
	branchAt(e, job, savedHead(t, e, job))
	moveOn := func() {
		fakeForge(e).BlobsFunc = nil
		if _, err := storeOf(e).Cancel(t.Context(), job.ID, "bob"); err != nil {
			t.Error(err)
		}
	}
	fakeForge(e).BlobsFunc = func(ctx context.Context, repo forge.RepoRef, at string, paths []string) (string, map[string]string, error) {
		moveOn()
		return fakeForge(e).Blobs(ctx, repo, at, paths)
	}
	err := approvalOf(t, e, job)
	if err == nil || errors.Is(err, record.ErrNotFound) {
		t.Errorf("err = %v, want it to say that the job moved on", err)
	}
	if got := reloaded(t, e, job); got.State != jobs.Cancelled {
		t.Errorf("the job is %s, want it cancelled", got.State)
	}
}

func TestNoRunStartsBehindAGateWithCommitsThatItDidNotShow(t *testing.T) {
	atDeploy := func(t *testing.T) (*engine.Engine, record.Job, *runnerv1.RunRequest) {
		t.Helper()
		e, job := waitingAt(t, gated(bothGates), "g2")
		approve(t, e, job)
		return e, job, startsAt(t, e, "deploy")
	}
	rerunFrom := func(step string) func(*testing.T) (*engine.Engine, record.Job) {
		return func(t *testing.T) (*engine.Engine, record.Job) {
			e, job, run := atDeploy(t)
			failsAt(t, e, run, "deploy")
			branchAt(e, job, foreign)
			signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: step})
			return e, job
		}
	}
	for name, start := range map[string]func(*testing.T) (*engine.Engine, record.Job){
		"the first run after the approval": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job := waitingAt(t, gated(bothGates), "g1")
			approve(t, e, job)
			branchAt(e, job, foreign)
			return e, job
		},
		"a rerun from a later step": rerunFrom("build"),
		"a rerun from a later gate": rerunFrom("g2"),
		"a retry after a lost runner": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job, run := atBuild(t, gated(bothGates))
			branchAt(e, job, foreign)
			loseRunner(t, e, run)
			later(e, time.Hour)
			return e, job
		},
		"a retry after a failed run": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job, run := atBuild(t, gateShape{steps: bothGates, retries: 1})
			branchAt(e, job, foreign)
			failsAt(t, e, run, "build")
			return e, job
		},
		"the end of a usage limit": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job, run := atBuild(t, gated(bothGates))
			failsAt(t, e, run, "build", usageLimit(e, time.Minute))
			branchAt(e, job, foreign)
			later(e, time.Hour)
			return e, job
		},
		"an allowed push": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job, run := atBuild(t, gated(bothGates))
			failsAt(t, e, run, "build", func(c *runnerv1.Completion) { c.PushHeld = &runnerv1.PushHeld{Findings: []string{"x"}} })
			branchAt(e, job, foreign)
			signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build", AllowHeldPush: true, ReadRun: run.RunID})
			return e, job
		},
		"a step that a later gate sends back to": func(t *testing.T) (*engine.Engine, record.Job) {
			e, job := waitingAt(t, gateShape{steps: bothGates, sendBack: map[string]string{"g2": "build"}}, "g2")
			branchAt(e, job, foreign)
			if err := sendBack(t, e, job); err != nil {
				t.Fatal(err)
			}
			return e, job
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := start(t)
			queueRuns(t, e)
			if _, queued, err := storeOf(e).QueuedRunOf(t.Context(), job.ID); err != nil || !queued {
				t.Fatalf("the job has a run in the queue: %v, %v, want one", queued, err)
			}
			if run := assign(t, e); run != nil {
				t.Fatalf("a run starts at %q", run.ResumeFromStep)
			}
			if got := reloaded(t, e, job); got.State != jobs.Failed {
				t.Fatalf("the job is %s, want it failed", got.State)
			}
			if said := lastMessage(t, e, job.ID); !strings.Contains(said, `Run the job again from step "g1"`) {
				t.Errorf("the job says %q, want it to name the first gate", said)
			}
			if got := answersOf(t, e, job).RerunFrom; got != "g1" {
				t.Errorf("the job runs again from %q, want g1", got)
			}
			later(e, time.Hour)
			queueRuns(t, e)
			if run := assign(t, e); run != nil {
				t.Fatalf("a run starts at %q after Tsune refused it", run.ResumeFromStep)
			}
			signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "g1"})
			waitsAt(t, e, startsAt(t, e, "g1"), "g1")
			if err := approvalOf(t, e, job); err == nil {
				t.Error("the approval counts for commits that the gate does not show")
			}
		})
	}
}

func TestARunBehindAGateStartsWithTheCommitsThatTheJobPushed(t *testing.T) {
	e, job, run := atBuild(t, gated(bothGates))
	failsAt(t, e, run, "build")
	branchAt(e, job, "sha-"+run.RunID)
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build"})
	startsAt(t, e, "build")
}

func TestARunWithNoGateBeforeItStartsWithAnyCommit(t *testing.T) {
	e, job := jobWithGates(t, gated(bothGates))
	failsAt(t, e, startsAt(t, e, ""), "spec")
	branchAt(e, job, foreign)
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "spec"})
	startsAt(t, e, "spec")
}

func TestAMergeGateRunJudgesOnlyTheCommitThatTheRunBehindTheGateEndedAt(t *testing.T) {
	const ended = "ended"
	for name, test := range map[string]struct {
		change       *runnerv1.Change
		branch, pull string
		judged       bool
	}{
		"the same commit":               {changeEndedAt(t, ended), ended, ended, true},
		"a pull request that is behind": {changeEndedAt(t, ended), ended, "before", true},
		"another commit":                {changeEndedAt(t, ended), foreign, foreign, false},
		"another commit, and a pull request that is behind": {changeEndedAt(t, ended), foreign, ended, false},
		"a change with no commit":                           {changeEndedAt(t, ""), ended, ended, false},
		"no change":                                         {nil, ended, ended, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, job, run := atBuild(t, gateShape{steps: "checkout spec g1? build deploy", merge: true})
			judgedPull(e).PR.HeadSHA = test.pull
			branchAt(e, job, test.branch)
			completion := succeed(runnerv1.OutcomeNoChange, "Opened a pull request.")
			completion.Change = test.change
			complete(t, e, run.RunID, completion)
			if test.judged {
				if gate := assignRun(t, e); gate.HeadSHA != ended {
					t.Fatalf("the run is at %q, want a merge gate run at %q", gate.HeadSHA, ended)
				}
				return
			}
			if got := reloaded(t, e, job); got.State != jobs.PRReady || got.MergeGateHead != "" {
				t.Errorf("the job is %s with a merge gate run at %q, want it to wait for a person", got.State, got.MergeGateHead)
			}
			said := lastMessage(t, e, job.ID)
			if !strings.Contains(said, "merge it on the forge") {
				t.Errorf("the job says %q, want it to name the way to merge", said)
			}
			if known := test.change != nil && test.change.HeadSHA != ""; strings.Contains(said, "no gate showed") != known {
				t.Errorf("the job says %q, want the reason why Tsune does not merge", said)
			}
		})
	}
}

func TestTheEndOfARunBehindAGateWaitsForTheForge(t *testing.T) {
	e, job, run := atBuild(t, gateShape{steps: "checkout spec g1? build", merge: true})
	judgedPull(e)
	branchAt(e, job, "sha1")
	fakeForge(e).BlobsFunc = func(context.Context, forge.RepoRef, string, []string) (string, map[string]string, error) {
		return "", nil, forge.Classify(forge.Transient, errors.New("HTTP 502"))
	}
	completion := succeed(runnerv1.OutcomeNoChange, "Opened a pull request.")
	completion.Change = changeEndedAt(t, "sha1")
	if err := e.Complete(t.Context(), run.RunID, completion); err == nil {
		t.Fatal("the run ended with nobody to compare its commit")
	}
	fakeForge(e).BlobsFunc = nil
	complete(t, e, run.RunID, completion)
	if gate := assignRun(t, e); gate.HeadSHA != "sha1" {
		t.Fatalf("the run is at %q, want the merge gate run", gate.HeadSHA)
	}
}

func TestAPullRequestStartsItsJobsOnlyWithTheCommitsThatTheGateShowed(t *testing.T) {
	const ended = "ended"
	for name, test := range map[string]struct {
		branch string
		starts int
	}{
		"the same commit": {ended, 1},
		"another commit":  {foreign, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLinkedSetup(t)
			files := linkedFactorySources()
			files["pipelines/change.yaml"] = "description: Change one project.\nsteps:\n  - name: change\n    run: \"true\"\n  - name: ok\n    gate:\n      message: Fine?\n  - name: publish\n    run: \"true\"\n"
			settingsOf(s.eng).Change(func(now *live.Settings) { now.Factory = loadSources(t, files) })
			parent, err := s.plan(t, runs.Succeeded, runnerv1.LinkedJob{
				Repo: "acme/payments-api", Prompt: "Add currency.",
				OnPR: []runnerv1.LinkedJob{{Repo: "acme/storefront", Prompt: "Show it."}},
			})
			if err != nil {
				t.Fatal(err)
			}
			api := s.only(t, parent.ID)
			advance(t, s.eng, api.ID)
			waitsAt(t, s.eng, assignRun(t, s.eng), "ok")
			approve(t, s.eng, api)
			advance(t, s.eng, api.ID)
			run := assignRun(t, s.eng)
			s.forge.SetPR(api.Repo, api.Branch(), openPR())
			s.forge.SetCommit(api.Repo, test.branch, nil)
			s.forge.SetBranch(api.Repo, api.Branch(), test.branch)
			completion := succeed(runnerv1.OutcomePRReady, "Opened a pull request.")
			completion.Change = changeEndedAt(t, ended)
			complete(t, s.eng, run.RunID, completion)
			advance(t, s.eng, api.ID)
			if started := s.children(t, api.ID); len(started) != test.starts {
				t.Errorf("jobs = %+v, want %d", started, test.starts)
			}
		})
	}
}
