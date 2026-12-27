package engine_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

type peopleWithNoAccount struct{}

func (peopleWithNoAccount) Account(context.Context, jobs.ActsFor, string) (forge.Account, error) {
	return forge.Account{}, nil
}

func (peopleWithNoAccount) Credit(context.Context, jobs.ActsFor, string) (forge.Identity, error) {
	return forge.Identity{}, nil
}

func personMerge(e *engine.Engine) engine.PersonMerge {
	return engine.PersonMerge{
		Access: anyJobWritable{storeOf(e)}, Jobs: storeOf(e), Runs: storeOf(e), People: peopleWithNoAccount{},
		Forges: func() forge.Forges { return e.Live.Settings().Forges }, Signals: e, Log: io.Discard,
	}
}

func heldPull(t *testing.T, heads ...string) (*engine.Engine, *forgetest.Pull, record.Job) {
	t.Helper()
	e := newMergingEngine(t)
	pull := judgedPull(e)
	job := newJob(t, e, record.NewJob{})
	for i, head := range heads {
		if i > 0 {
			runAgain(t, e, job)
		}
		holdAt(t, e, pull, job, head)
	}
	return e, pull, job
}

func runAgain(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	if _, err := storeOf(e).Rerun(t.Context(), job.ID, "alice", ""); err != nil {
		t.Fatal(err)
	}
}

func toTheMergeGateRunOf(t *testing.T, e *engine.Engine, pull *forgetest.Pull, head string) *runnerv1.RunRequest {
	t.Helper()
	pull.PR.HeadSHA = head
	opened(t, e, assignRun(t, e))
	gate := assignRun(t, e)
	if gate.HeadSHA != head {
		t.Fatalf("run = %+v, want the merge gate run of %s", gate, head)
	}
	return gate
}

func holdAt(t *testing.T, e *engine.Engine, pull *forgetest.Pull, job record.Job, head string) {
	t.Helper()
	end(t, e, toTheMergeGateRunOf(t, e, pull, head), &runnerv1.Ship{
		Verdict: runnerv1.ReviewAccepted, Head: head, MergeGateDecision: contract.GateHumanReview, MergeGateRisk: contract.RiskHigh, MergeGateReason: "Drops a column.",
	})
	if got := reloaded(t, e, job); got.State != jobs.PRReady || got.MergeGateDecision != contract.GateHumanReview {
		t.Fatalf("job = %s with the verdict %q, want its pull request held for a person", got.State, got.MergeGateDecision)
	}
}

func refusedMerge(t *testing.T, err error, because engine.Because, says string) {
	t.Helper()
	var refused *engine.RefusedError
	if !errors.As(err, &refused) || refused.Because != because || !strings.Contains(err.Error(), says) {
		t.Errorf("err = %v, want a refusal that says %q", err, says)
	}
}

const (
	judgedSince = "since you read"
	noneWaits   = "has no pull request that waits for a person"
)

func merges(t *testing.T, pull *forgetest.Pull, want ...string) {
	t.Helper()
	if !slices.Equal(pull.Merged, want) {
		t.Errorf("merges sent to the forge = %v, want %v", pull.Merged, want)
	}
}

func TestAPersonMergesOnlyTheCommitThatTheyRead(t *testing.T) {
	e, pull, job := heldPull(t, "sha1", "sha2")
	looks := pull.Looks

	_, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", "sha1")
	refusedMerge(t, err, engine.StateForbids, judgedSince)
	merges(t, pull)
	if pull.Looks != looks {
		t.Errorf("the refused merge read the pull request %d times on the forge, want 0", pull.Looks-looks)
	}
	if got := reloaded(t, e, job); got.State != jobs.PRReady || got.SentMerge != nil {
		t.Errorf("job = %s with the sent merge %+v, want it held as before", got.State, got.SentMerge)
	}

	if _, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", "sha2"); err != nil {
		t.Fatalf("the merge of someone who read the commit: %v", err)
	}
	merges(t, pull, "sha2")
}

func TestAMergeThatNamesNoCommitMergesTheOneJudgedLast(t *testing.T) {
	e, pull, job := heldPull(t, "sha1", "sha2")
	if _, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", ""); err != nil {
		t.Fatal(err)
	}
	merges(t, pull, "sha2")
}

func TestOnlyTheFullIDOfTheJudgedCommitMerges(t *testing.T) {
	e, pull, job := heldPull(t, "sha1")
	for name, read := range map[string]string{
		"the start of the ID": "sha", "more than the ID": "sha11", "capitals": "SHA1", "a space": " ", "a space after the ID": "sha1 ",
		"a NUL": "\x00", "the job's ID": job.ID, "a long text": strings.Repeat("a", 100_000),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", read)
			refusedMerge(t, err, engine.StateForbids, judgedSince)
		})
	}
	merges(t, pull)
}

func TestAJobThatRanAgainMergesNothingBeforeItsNewVerdict(t *testing.T) {
	e, pull, job := heldPull(t, "sha1")
	nothingMerges := func(when string) {
		t.Helper()
		looks := pull.Looks
		for _, read := range []string{"sha1", "sha2", ""} {
			_, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", read)
			refusedMerge(t, err, engine.StateForbids, noneWaits)
		}
		if merges(t, pull); pull.Looks != looks {
			t.Errorf("%s: a refused merge read the forge", when)
		}
	}
	runAgain(t, e, job)
	nothingMerges("before its run")
	toTheMergeGateRunOf(t, e, pull, "sha2")
	nothingMerges("while its merge gate run judges the new commit")
}

type runsAfter func() ([]record.Run, error)

func (read runsAfter) RunsOf(context.Context, string) ([]record.Run, error) { return read() }

func TestAMergeNamesTheCommitAgainWhenTheMergeGateJudgesAnotherOneMeanwhile(t *testing.T) {
	e, pull, job := heldPull(t, "sha1")
	merge := personMerge(e)
	merge.Runs = runsAfter(func() ([]record.Run, error) {
		runAgain(t, e, job)
		holdAt(t, e, pull, job, "sha2")
		return storeOf(e).RunsOf(t.Context(), job.ID)
	})
	_, err := merge.Merge(t.Context(), job.ID, "alice", "", "sha1")
	refusedMerge(t, err, engine.StateForbids, judgedSince)
	merges(t, pull)
}

func sentWithNoAnswer(t *testing.T, e *engine.Engine, pull *forgetest.Pull, job record.Job, head string) {
	t.Helper()
	pull.MergeErr = forge.Classify(forge.Transient, errors.New("bad gateway"))
	_, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", head)
	refusedMerge(t, err, engine.ForgeSilent, "try again")
	pull.MergeErr = nil
	if sent := reloaded(t, e, job).SentMerge; sent == nil || sent.Head != head || sent.By != "alice" {
		t.Fatalf("sent merge = %+v, want alice's of %s", sent, head)
	}
}

func TestASecondClickAfterASentMergeStillWorks(t *testing.T) {
	for name, read := range map[string]string{"with the commit": "sha1", "with no commit": ""} {
		t.Run(name+", once it landed", func(t *testing.T) {
			e, pull, job := heldPull(t, "sha1")
			sentWithNoAnswer(t, e, pull, job, "sha1")
			pull.PR.State = forge.PRMerged
			got, err := personMerge(e).Merge(t.Context(), job.ID, "bob", "", read)
			if err != nil || got.MergedBy != jobs.MergedByPerson || got.SentMerge != nil {
				t.Fatalf("job = %+v, %v, want the sent merge to count", got, err)
			}
			merges(t, pull, "sha1")
		})
		t.Run(name+", when it did not land", func(t *testing.T) {
			e, pull, job := heldPull(t, "sha1")
			sentWithNoAnswer(t, e, pull, job, "sha1")
			if _, err := personMerge(e).Merge(t.Context(), job.ID, "bob", "", read); err != nil {
				t.Fatal(err)
			}
			merges(t, pull, "sha1", "sha1")
		})
	}
}

func TestASentMergeCountsOnlyForSomeoneWhoReadItsCommit(t *testing.T) {
	for name, state := range map[string]forge.PRState{"that landed": forge.PRMerged, "that did not land": forge.PROpen} {
		t.Run(name, func(t *testing.T) {
			e, pull, job := heldPull(t, "sha0", "sha1")
			sentWithNoAnswer(t, e, pull, job, "sha1")
			pull.PR.State = state
			looks := pull.Looks
			_, err := personMerge(e).Merge(t.Context(), job.ID, "bob", "", "sha0")
			refusedMerge(t, err, engine.StateForbids, judgedSince)
			merges(t, pull, "sha1")
			if pull.Looks != looks {
				t.Error("the refused merge read the forge")
			}
			if got := reloaded(t, e, job); got.SentMerge == nil || got.SentMerge.Head != "sha1" || got.MergedBy != "" {
				t.Errorf("sent merge = %+v, merged by %q, want alice's sent merge kept", got.SentMerge, got.MergedBy)
			}
		})
	}
}

func TestASentMergeDoesNotCoverTheCommitOfALaterVerdict(t *testing.T) {
	e, pull, job := heldPull(t, "sha1")
	sentWithNoAnswer(t, e, pull, job, "sha1")
	runAgain(t, e, job)
	holdAt(t, e, pull, job, "sha2")

	_, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", "sha1")
	refusedMerge(t, err, engine.StateForbids, judgedSince)
	merges(t, pull, "sha1")
	if _, err := personMerge(e).Merge(t.Context(), job.ID, "alice", "", "sha2"); err != nil {
		t.Fatal(err)
	}
	merges(t, pull, "sha1", "sha2")
}
