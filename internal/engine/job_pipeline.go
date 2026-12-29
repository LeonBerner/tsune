package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

// Each poll of a runner asks for the pipeline of each job in the queue, so with more of them than this, a poll reads the database.
const maxCachedPipelines = 256

type noPipeline int

const (
	pipelineMissing noPipeline = iota
	candidateRefused
	filesLost
	filesDoNotFit
)

// noPipelineError stays until a person acts, except when Tsune cannot read the candidate of an eval job now. Any other error of jobPipeline can go away with a later read.
type noPipelineError struct {
	because noPipeline
	reason  string
}

func (e *noPipelineError) Error() string { return e.reason }

func noPipelineReason(err error) string {
	if none, ok := errors.AsType[*noPipelineError](err); ok {
		return none.reason
	}
	return "Tsune could not read the files that the job took from its repository."
}

func mayReadLater(err error) bool {
	_, stays := errors.AsType[*noPipelineError](err)
	return err != nil && !stays
}

type pipelineKey struct{ config, files, pipeline string }

type cachedPipeline struct {
	filled factory.JobFactory
	err    error
}

// The engine's mutex guards pipelineCache. All that ask for a pipeline share it, so nobody may change what it holds.
type pipelineCache struct {
	byKey map[pipelineKey]cachedPipeline
	order []pipelineKey
}

func (c *pipelineCache) put(key pipelineKey, pipeline cachedPipeline) {
	if _, ok := c.byKey[key]; ok {
		return
	}
	if c.byKey == nil {
		c.byKey = map[pipelineKey]cachedPipeline{}
	}
	if len(c.order) >= maxCachedPipelines {
		delete(c.byKey, c.order[0])
		c.order = c.order[1:]
	}
	c.byKey[key] = pipeline
	c.order = append(c.order, key)
}

// jobPipeline is the pipeline of the person with its work part filled by the files that the job holds. Each decision about a
// job takes its steps, agents, skills and harnesses from here, and never from the factory alone.
func (e *Engine) jobPipeline(ctx context.Context, cfg *runConfig, job record.Job) (factory.JobFactory, error) {
	person, ok := cfg.factory.Pipeline(job.Agent)
	if !ok {
		return factory.JobFactory{}, &noPipelineError{pipelineMissing, missingPipelineMessage(job.Agent)}
	}
	if job.RepositoryFiles == "" {
		return factory.JobFactory{Pipeline: person}, nil
	}
	key := pipelineKey{cfg.hash, job.RepositoryFiles, job.Agent}
	e.mu.RLock()
	cached, ok := e.pipelines.byKey[key]
	e.mu.RUnlock()
	if ok {
		return cached.filled, cached.err
	}
	files, err := e.repositoryFiles(ctx, job.RepositoryFiles)
	if err != nil {
		return factory.JobFactory{}, err
	}
	filled, err := cfg.factory.WithRepositoryFiles(job.Agent, files)
	if err != nil {
		filled, err = factory.JobFactory{}, &noPipelineError{filesDoNotFit, jobs.Sentence(err.Error())}
	}
	if cfg.hash != "" {
		e.mu.Lock()
		e.pipelines.put(key, cachedPipeline{filled, err})
		e.mu.Unlock()
	}
	return filled, err
}

func (e *Engine) repositoryFiles(ctx context.Context, hash string) (map[string]string, error) {
	lost := func(how string) error {
		return &noPipelineError{filesLost, "The files that the job took from its repository are " + how + "."}
	}
	if e.Snapshots == nil {
		return nil, lost("gone")
	}
	files, err := e.Snapshots.RepositoryFiles(ctx, hash)
	switch {
	case errors.Is(err, factory.ErrNotFound):
		return nil, lost("gone")
	case errors.Is(err, factory.ErrDamaged):
		return nil, lost("damaged")
	case err != nil:
		return nil, fmt.Errorf("read the files that the job took from its repository: %w", err)
	}
	return files, nil
}

func (e *Engine) nextPipeline(ctx context.Context, job record.Job) foundPipeline {
	cfg, err := e.configForJob(ctx, job)
	if err != nil {
		return foundPipeline{err: &noPipelineError{candidateRefused, candidateRefusal(err)}}
	}
	return e.pipelineFrom(ctx, cfg, job)
}

func (e *Engine) pipelineFrom(ctx context.Context, cfg *runConfig, job record.Job) foundPipeline {
	filled, err := e.jobPipeline(ctx, cfg, job)
	return foundPipeline{cfg, filled, err}
}

type foundPipeline struct {
	cfg *runConfig
	factory.JobFactory
	err error
}

func (f foundPipeline) ofPerson(job record.Job) factory.Pipeline {
	if f.cfg == nil {
		return factory.Pipeline{}
	}
	person, _ := f.cfg.factory.Pipeline(job.Agent)
	return person
}

// shown is only for a page. If the job has no pipeline, it gives that of the person.
func (f foundPipeline) shown(job record.Job) factory.JobFactory {
	if f.err != nil {
		return factory.JobFactory{Pipeline: f.ofPerson(job)}
	}
	return f.JobFactory
}

// PipelineOf is for a page of the job. It has no steps when nobody can read the candidate factory of an eval job.
func (e *Engine) PipelineOf(ctx context.Context, job record.Job, history []record.Run) factory.JobFactory {
	if job.State == jobs.Working && len(history) > 0 {
		if last := history[len(history)-1]; last.Status == runs.Queued || last.Status == runs.Running {
			cfg, _ := e.resolveConfig(ctx, last)
			return e.pipelineFrom(ctx, cfg, job).shown(job)
		}
	}
	return e.nextPipeline(ctx, job).shown(job)
}

func (e *Engine) PipelineOfRunning(ctx context.Context, running record.RunnerJob) factory.JobFactory {
	job := record.Job{Agent: running.Pipeline, Job: jobs.Job{RepositoryFiles: running.RepositoryFiles}}
	return e.pipelineFrom(ctx, e.currentConfig(), job).shown(job)
}

// checkStartOptions is for a run from the first step. The intake checked the options only against the agents of the person, and not
// at all for an eval of a job that holds files.
func checkStartOptions(job record.Job, pipeline factory.JobFactory) error {
	if !job.Eval && !pipeline.UsesRepository() || job.ResumeFromStep != "" || job.MergeGateHead != "" {
		return nil
	}
	if err := pipeline.Pipeline.CheckAgentOptions(job.AgentOptions); err != nil {
		return &cannotRunError{jobs.Sentence("The options of the job do not fit its pipeline: " + err.Error())}
	}
	return nil
}
