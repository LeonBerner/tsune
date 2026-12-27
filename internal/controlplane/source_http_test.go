package controlplane_test

import (
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

func startInTheWebApp(t *testing.T, p *planetest.Plane, key string) *tsunev1.Job {
	t.Helper()
	return planetest.Must(t, p.SignIn(t, p.Operator.Token).Jobs.CreateJob, planetest.NewJob(key)).Job
}

func TestEachJobSaysWhereItStartedAndListsFilterByIt(t *testing.T) {
	p := planetest.Start(t, planetest.Options{})
	fromAPI := p.StartJob(t, planetest.NewJob("k1"))
	fromWeb := startInTheWebApp(t, p, "ui-k2")
	fromLinear, _, err := p.Stores.Jobs.CreateJob(t.Context(), record.NewJob{ActsFor: jobs.ActsForOperator, Source: "linear", Origin: "linear", SourceURL: "https://linear.app/x/issue/ENG-1", Repo: "owner/repo", Title: "Fix", Body: "Fix it", Agent: "default", CreatedBy: "linear", SourceKey: "linear:1"})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][2]string{fromAPI.Id: {record.OriginAPI}, fromWeb.Id: {record.OriginWeb}, fromLinear.ID: {"linear", "https://linear.app/x/issue/ENG-1"}} {
		if got := p.Job(t, id).Job; got.Source != want[0] || got.SourceUrl != want[1] {
			t.Errorf("job = %v, want one from %s with the link %q", got, want[0], want[1])
		}
	}

	if found := listed(t, p, &tsunev1.ListJobsRequest{Source: "web"}).Jobs; len(found) != 1 || found[0].Id != fromWeb.Id {
		t.Fatalf("web jobs = %v", found)
	}
	if found := listed(t, p, &tsunev1.ListJobsRequest{Source: "api"}).Jobs; len(found) != 1 || found[0].Id != fromAPI.Id {
		t.Fatalf("api jobs = %v", found)
	}
	list := listed(t, p, &tsunev1.ListJobsRequest{})
	if len(list.Jobs) != 3 || len(list.Sources) != 3 {
		t.Fatalf("jobs = %v, sources = %v", list.Jobs, list.Sources)
	}
}
