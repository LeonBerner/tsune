package controlplane_test

import (
	"context"
	"strings"
	"testing"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
)

func TestCallsDoNotWaitForTheForgeThatAJobReads(t *testing.T) {
	const tip = "1111111111111111111111111111111111111111"
	inside := map[string]string{}
	for name, body := range repositoryWith("draft", "build") {
		inside[".tsune/"+name] = body
	}
	fake := forgetest.New()
	fake.SetCommit(planetest.Repository, tip, inside)
	fake.SetBranch(planetest.Repository, "main", tip)
	reading, answer := make(chan struct{}, 1), make(chan struct{})
	fake.OnRead = func(ctx context.Context, _ forgetest.RepositoryRead) error {
		select {
		case reading <- struct{}{}:
		default:
		}
		select {
		case <-answer:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	p := planetest.Start(t, planetest.Options{Factory: personFactory(t, ""), Forges: forge.Forges{forge.GitHubHost: fake}})

	started := p.StartJob(t, planetest.NewJob("started")).Id
	for len(reading) == 0 {
		if len(p.Job(t, started).Runs) > 0 {
			t.Fatal("the job has a run, but nobody read the files of its repository")
		}
		time.Sleep(20 * time.Millisecond)
	}
	again, replied := p.StartJob(t, planetest.NewJob("again")).Id, p.StartJob(t, planetest.NewJob("replied")).Id
	for _, id := range []string{again, replied} {
		planetest.Must(t, p.Operator.Jobs.CancelJob, &tsunev1.CancelJobRequest{JobId: id})
	}
	planetest.Must(t, p.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: again})
	planetest.Must(t, p.Operator.Jobs.ReplyJob, &tsunev1.ReplyJobRequest{JobId: replied, Message: "Go on."})
	for _, id := range []string{started, again, replied} {
		if page := p.Job(t, id); page.Job.State != tsunev1.JobState_JOB_STATE_QUEUED || len(page.Runs) != 0 {
			t.Errorf("while the forge holds its answer, the job is %s with the runs %+v, want it in the queue with none", page.Job.State, page.Runs)
		}
	}

	close(answer)
	p.Queued(t, started, again, replied)
	for _, id := range []string{started, again, replied} {
		if got := shownSteps(p.Job(t, id)); got != shownOfTheRepository {
			t.Errorf("the job has %s, want %s", got, shownOfTheRepository)
		}
	}
	if strings.Contains(p.Log.String(), "context deadline exceeded") {
		t.Errorf("a call waited until its deadline:\n%s", p.Log)
	}
}
