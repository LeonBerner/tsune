package jobstore

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	eventsv1 "github.com/LeonBerner/tsune/api/events/v1"
	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

const defaultBranchTip = "0123456789abcdef0123456789abcdef01234567"

func filesNamed(text string) map[string]string {
	return map[string]string{"agents/implement.md": text, "skills/house/logo.png": "\x89PNG\xff\x00" + text}
}

func keepRepositoryFiles(t *testing.T, store *Store, saved *factory.Store, job record.Job, files map[string]string) string {
	t.Helper()
	snapshot, err := saved.ForRepository(files)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := store.KeepRepositoryFiles(t.Context(), job.ID, snapshot, defaultBranchTip)
	if err != nil {
		t.Fatal(err)
	}
	if kept.RepositoryFiles == "" || kept.RepositoryFiles != snapshot.Hash() {
		t.Fatalf("the job holds the files %q, want the hash %q of what it was given", kept.RepositoryFiles, snapshot.Hash())
	}
	return kept.RepositoryFiles
}

func requireRepositoryFiles(t *testing.T, saved *factory.Store, hash string, want map[string]string) {
	t.Helper()
	if got, err := saved.RepositoryFiles(t.Context(), hash); err != nil || !maps.Equal(got, want) {
		t.Errorf("the files %q = %q, %v, want %q", hash, got, err, want)
	}
}

func requireNoRepositoryFiles(t *testing.T, saved *factory.Store, hash string) {
	t.Helper()
	if got, err := saved.RepositoryFiles(t.Context(), hash); !errors.Is(err, factory.ErrNotFound) {
		t.Errorf("the files %q = %q, %v, want them gone", hash, got, err)
	}
}

func createAs(t *testing.T, store *Store, request record.NewJob) record.Job {
	t.Helper()
	job, created, err := store.CreateJob(t.Context(), request)
	if err != nil || !created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	return job
}

func TestAJobKeepsTheFilesOfItsRepository(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	job := createJob(t, store, "api:first")
	hash := keepRepositoryFiles(t, store, saved, job, filesNamed("first"))
	requireRepositoryFiles(t, saved, hash, filesNamed("first"))

	linked, fork := request("api:linked"), forkRequest("fork:first")
	linked.ParentJobID, fork.ForkOf = job.ID, job.ID
	for name, request := range map[string]record.NewJob{"a new job": request("api:new"), "a linked job": linked, "a fork": fork} {
		if made := createAs(t, store, request); made.RepositoryFiles != "" {
			t.Errorf("%s holds the files %q, want it to read them at its first run", name, made.RepositoryFiles)
		}
	}

	later, err := saved.ForRepository(filesNamed("a moment later"))
	if err != nil {
		t.Fatal(err)
	}
	if second, err := store.KeepRepositoryFiles(t.Context(), job.ID, later, defaultBranchTip); err != nil || second.RepositoryFiles != hash {
		t.Errorf("a second look at the same moment = %q, %v, want the files %q that the job has", second.RepositoryFiles, err, hash)
	}
	completeRun(t, store, claimRun(t, store, job).Run.ID, jobs.Failed)
	if got := reload(t, store, job.ID).RepositoryFiles; got != hash {
		t.Errorf("after a run the job holds the files %q, want %q", got, hash)
	}

	records, err := store.Events(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for _, logged := range records {
		if logged.Type == eventsv1.RepoFilesRead {
			reads = append(reads, string(logged.Body))
		}
	}
	if len(reads) != 1 || !strings.Contains(reads[0], hash) || !strings.Contains(reads[0], defaultBranchTip) {
		t.Errorf("the log has the reads %q, want one with the hash and the commit", reads)
	}
}

func TestARepositoryWithNoFilesIsNotAJobThatDidNotReadThem(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	notRead, none := createJob(t, store, "api:not-read"), createJob(t, store, "api:none")
	hash := keepRepositoryFiles(t, store, saved, none, map[string]string{})
	requireRepositoryFiles(t, saved, hash, nil)
	if got := reload(t, store, none.ID).RepositoryFiles; got != hash {
		t.Errorf("a job whose repository has no files holds %q, want %q", got, hash)
	}
	if got := reload(t, store, notRead.ID).RepositoryFiles; got != "" {
		t.Errorf("a job that did not read the files holds %q, want none", got)
	}
	if _, err := store.KeepRepositoryFiles(t.Context(), notRead.ID, nil, defaultBranchTip); err == nil {
		t.Error("a job kept files that nobody read")
	}
}

func TestRepositoryFilesStayForAsLongAsAJobHoldsThem(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	now := time.Now().UTC()
	pass := func(d time.Duration) {
		now = now.Add(d)
		at := now
		store.SetClock(func() time.Time { return at })
		saved.SetClock(func() time.Time { return at })
	}
	prune := func() {
		t.Helper()
		if _, err := saved.PruneSnapshots(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}
	pass(0)
	waits, twin, deleted := createJob(t, store, "api:waits"), createJob(t, store, "api:twin"), createJob(t, store, "api:deleted")
	shared := keepRepositoryFiles(t, store, saved, waits, filesNamed("shared"))
	if keepRepositoryFiles(t, store, saved, twin, filesNamed("shared")) != shared {
		t.Error("equal files have two hashes")
	}
	alone := keepRepositoryFiles(t, store, saved, deleted, filesNamed("alone"))
	pauseAtGate(t, store, waits, jobs.Gate{Step: "approve"}, nil, true)
	for _, job := range []record.Job{twin, deleted} {
		if _, err := store.Cancel(t.Context(), job.ID, "alice"); err != nil {
			t.Fatal(err)
		}
	}

	pass(7 * 24 * time.Hour)
	prune()
	requireRepositoryFiles(t, saved, shared, filesNamed("shared"))
	requireRepositoryFiles(t, saved, alone, filesNamed("alone"))

	for _, job := range []record.Job{twin, deleted} {
		if err := store.DeleteJob(t.Context(), job.ID); err != nil {
			t.Fatal(err)
		}
	}
	prune()
	requireRepositoryFiles(t, saved, shared, filesNamed("shared"))
	requireNoRepositoryFiles(t, saved, alone)

	if _, err := store.Cancel(t.Context(), waits.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Rerun(t.Context(), waits.ID, "alice", ""); err != nil {
		t.Fatal(err)
	}
	prune()
	requireNoRepositoryFiles(t, saved, shared)
}

func TestAnEvalJobHoldsTheRepositoryFilesOfTheJobThatItReplays(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	original := createJob(t, store, "api:original")
	hash := keepRepositoryFiles(t, store, saved, original, filesNamed("first"))
	completeRun(t, store, claimRun(t, store, original).Run.ID, jobs.Failed)

	eval := createAs(t, store, evalRequest("eval:1", original.ID, saved.ForRun("candidate", []byte("candidate"))))
	if eval.RepositoryFiles != hash {
		t.Fatalf("the eval job holds the files %q, want %q of the job that it replays", eval.RepositoryFiles, hash)
	}
	if err := store.DeleteJob(t.Context(), original.ID); err != nil {
		t.Fatal(err)
	}
	saved.SetClock(func() time.Time { return time.Now().Add(2 * factory.SnapshotGrace) })
	if _, err := saved.PruneSnapshots(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	requireRepositoryFiles(t, saved, hash, filesNamed("first"))
}

func TestAnEvalJobOfAJobThatIsGoneIsRefused(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	original := createJob(t, store, "api:original")
	completeRun(t, store, claimRun(t, store, original).Run.ID, jobs.Failed)
	if err := store.DeleteJob(t.Context(), original.ID); err != nil {
		t.Fatal(err)
	}
	if job, _, err := store.CreateJob(t.Context(), evalRequest("eval:gone", original.ID, saved.ForRun("candidate", []byte("candidate")))); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("CreateJob = %+v, %v, want no job, because the one to replay is gone", job, err)
	}
}

type keptDuring struct {
	factory.RunSnapshot
	during func()
}

func (k keptDuring) Keep(ctx context.Context, tx *sql.Tx) error {
	k.during()
	return k.RunSnapshot.Keep(ctx, tx)
}

func TestAPruneKeepsTheRepositoryFilesThatAnEvalJobIsBeingCreatedWith(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	original := createJob(t, store, "api:original")
	hash := keepRepositoryFiles(t, store, saved, original, filesNamed("first"))
	completeRun(t, store, claimRun(t, store, original).Run.ID, jobs.Failed)
	later := time.Now().Add(2 * factory.SnapshotGrace)
	saved.SetClock(func() time.Time { return later })

	letGo := make(chan error, 1)
	snapshot := keptDuring{saved.ForRun("candidate", []byte("candidate")), func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, err := store.Rerun(t.Context(), original.ID, "alice", "")
			if err == nil {
				_, err = saved.PruneSnapshots(t.Context(), "")
			}
			letGo <- err
		}()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}}
	eval := createAs(t, store, evalRequest("eval:race", original.ID, snapshot))
	if err := <-letGo; err != nil {
		t.Fatal(err)
	}
	if got := reload(t, store, original.ID).RepositoryFiles; got != "" {
		t.Errorf("the job that ran again holds the files %q, want none", got)
	}
	if eval.RepositoryFiles != hash {
		t.Fatalf("the eval job holds the files %q, want %q", eval.RepositoryFiles, hash)
	}
	requireRepositoryFiles(t, saved, hash, filesNamed("first"))
}

func TestARunIsForTheFilesThatItsJobHoldsNow(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	queue := func(job record.Job, files string) error {
		_, err := store.QueueRun(t.Context(), job.ID, runnerv1.StepsHarness, nil, 0, nil, files)
		return err
	}
	none, holds := createJob(t, store, "api:none"), createJob(t, store, "api:holds")
	hash := keepRepositoryFiles(t, store, saved, holds, filesNamed("first"))
	for name, test := range map[string]struct {
		job   record.Job
		files string
	}{
		"steps of files that the job does not hold":   {none, hash},
		"steps with no files, and the job holds some": {holds, ""},
		"steps of other files than those of the job":  {holds, strings.Repeat("0", 64)},
	} {
		if err := queue(test.job, test.files); !errors.Is(err, jobs.ErrNoRunDue) {
			t.Errorf("%s: err = %v, want %v", name, err, jobs.ErrNoRunDue)
		}
	}
	for _, job := range []struct {
		record.Job
		files string
	}{{none, ""}, {holds, hash}} {
		if err := queue(job.Job, job.files); err != nil {
			t.Errorf("the files %q of the job: %v", job.files, err)
		}
	}
}
