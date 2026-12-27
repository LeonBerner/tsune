package engine_test

import (
	"context"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

type noCheckpoint struct{}

func (noCheckpoint) LatestCheckpoint(context.Context, string) (string, *runnerv1.Checkpoint, error) {
	return "", nil, jobs.ErrNoCheckpoint
}

type anyFactory struct{ loaded *factory.Factory }

func (a anyFactory) JobFactory(context.Context, record.Job) (*factory.Factory, error) {
	return a.loaded, nil
}

func (anyFactory) Answers(context.Context, record.Job) (engine.Answers, error) {
	return engine.Answers{}, nil
}

func TestAGateWithNoCheckpointShowsNoJobsToStart(t *testing.T) {
	loaded := &factory.Factory{Pipelines: map[string]factory.Pipeline{"approved": {Name: "approved", Steps: []runnerv1.Step{
		{Name: "approve", Gate: &runnerv1.Gate{}},
		{Name: "start-work", Trigger: &runnerv1.Trigger{From: "jobs.json", Pipelines: []string{"approved"}, Max: 1}},
	}}}}
	actions := engine.PersonActions{Jobs: noCheckpoint{}, Judge: anyFactory{loaded}}
	waiting := record.Job{Agent: "approved", Job: jobs.Job{State: jobs.Waiting, Gate: &jobs.Gate{Step: "approve"}}}
	if triggers, err := actions.GateTriggers(t.Context(), waiting); err != nil || len(triggers) != 0 {
		t.Fatalf("GateTriggers = %v, %v; want none and no error", triggers, err)
	}
}
