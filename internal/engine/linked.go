package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// A refusedTrigger starts none of the run's linked jobs: half a change across
// repositories is worse than none.
type refusedTrigger struct {
	step, reason string
}

// A step wrote the file that linkedTriggers reads, so nothing in it is trusted.
// An entry's place in the file is in its source key, so a second delivery of
// the completion starts each one once.
func (e *Engine) linkedTriggers(ctx context.Context, fac *factory.Factory, parent record.Job, run record.Run, gate string, declared *runnerv1.Trigger, reported runnerv1.TriggerRequest) ([]record.Trigger, *refusedTrigger, error) {
	refuse := func(reason string) ([]record.Trigger, *refusedTrigger, error) {
		return nil, &refusedTrigger{step: reported.Step, reason: reason}, nil
	}
	if reported.Pipeline != "" || len(reported.Vars) > 0 {
		return refuse(fmt.Sprintf("step %s reads its jobs from %s, and reported pipeline %q instead", reported.Step, declared.From, reported.Pipeline))
	}
	if count := contract.CountLinkedJobs(reported.Jobs); count > declared.Max {
		return refuse(fmt.Sprintf("%s asks for %d linked jobs, and step %s allows at most %d", declared.From, count, reported.Step, declared.Max))
	}
	var approved *record.PlannedStep
	if gate != "" {
		shown, reason, err := e.shownBy(ctx, parent.ID, gate, reported.Step, declared.From)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			return refuse(reason)
		}
		if !shown.Missing {
			approved = &shown
		}
	}
	if approved != nil {
		same, err := sameList(approved.Listed, reported.Jobs)
		if err != nil {
			return nil, nil, err
		}
		if !same {
			return refuse(fmt.Sprintf("%s changed after gate %s showed it, so the jobs it lists now were not approved", declared.From, gate))
		}
	}
	if len(reported.Jobs) == 0 {
		return nil, nil, nil
	}
	plan, err := e.linkedPlan(ctx, fac, parent, reported.Step, declared)
	if err != nil {
		return nil, nil, err
	}
	var pending []record.Trigger
	var reason string
	if approved == nil {
		pending, reason = plan.check(reported.Jobs, declared.From+" entry")
	} else {
		// The outbox starts each job with the factory of now, so an older one could let only a part of the plan start.
		plan.fac = e.currentFactory()
		pending, reason = approved.Jobs, plan.checkAgain(approved.Jobs, declared.From+" entry")
	}
	if reason != "" {
		return refuse(reason)
	}
	for index := range pending {
		pending[index].SourceKey = fmt.Sprintf("trigger:%s:%s:%d", run.ID, reported.Step, index)
		pending[index] = e.childOf(parent, pending[index])
	}
	return pending, nil, nil
}

func (e *Engine) childOf(parent record.Job, trigger record.Trigger) record.Trigger {
	trigger.ParentJobID, trigger.SourceURL = parent.ID, e.JobURL(parent.ID)
	trigger.CreatedBy, trigger.ActsFor = record.OriginTrigger, parent.ActsFor
	// Only the jobs that start later are checked again against the home.
	trigger.Home = ""
	return trigger
}

type linkedPlan struct {
	fac      *factory.Factory
	parent   record.Job
	step     string
	declared *runnerv1.Trigger
	projects []string
}

func (e *Engine) linkedPlan(ctx context.Context, fac *factory.Factory, parent record.Job, step string, declared *runnerv1.Trigger) (linkedPlan, error) {
	projects, err := e.homeProjectsOf(ctx, parent.Repo)
	if err != nil {
		return linkedPlan{}, fmt.Errorf("read the projects of %s: %w", parent.Repo, err)
	}
	return linkedPlan{fac: fac, parent: parent, step: step, declared: declared, projects: projects}, nil
}

func (p linkedPlan) target(named, pipeline string) (repo string, target factory.Pipeline, reason string) {
	repo, ok := linkedRepo(p.parent.Repo, p.projects, named)
	if !ok {
		return "", target, fmt.Sprintf("%s is neither %s nor a project whose home repository it is", named, p.parent.Repo)
	}
	if !slices.Contains(p.declared.Pipelines, pipeline) {
		return "", target, fmt.Sprintf("pipeline %q is not one step %s allows (%s)", pipeline, p.step, strings.Join(p.declared.Pipelines, ", "))
	}
	if target, ok = p.fac.Pipeline(pipeline); !ok {
		return "", target, fmt.Sprintf("pipeline %q does not exist", pipeline)
	}
	return repo, target, ""
}

func (p linkedPlan) check(entries []runnerv1.LinkedJob, place string) ([]record.Trigger, string) {
	checked := make([]record.Trigger, 0, len(entries))
	for index, entry := range entries {
		here := fmt.Sprintf("%s %d", place, index+1)
		if err := entry.Validate(); err != nil {
			return nil, fmt.Sprintf("%s: %v", here, err)
		}
		name := entry.Pipeline
		if name == "" {
			name = p.declared.Pipelines[0]
		}
		repo, target, reason := p.target(entry.Repo, name)
		if reason != "" {
			return nil, here + ": " + reason
		}
		if _, reserved := entry.Vars[factory.ReservedInputRepo]; reserved {
			return nil, fmt.Sprintf("%s: var %q is reserved", here, factory.ReservedInputRepo)
		}
		vars := buildChildVars(p.parent.Vars, target, entry.Vars)
		if _, err := target.ResolveVars(vars); err != nil {
			return nil, fmt.Sprintf("%s: pipeline %q: %v", here, name, err)
		}
		onPR, reason := p.check(entry.OnPR, here+" on_pr")
		if reason != "" {
			return nil, reason
		}
		onMerge, reason := p.check(entry.OnMerge, here+" on_merge")
		if reason != "" {
			return nil, reason
		}
		checked = append(checked, record.Trigger{
			Pipeline: name,
			Repo:     repo,
			Title:    strings.TrimSpace(entry.Title),
			Prompt:   entry.Prompt,
			Vars:     vars,
			Home:     p.parent.Repo,
			Later:    record.Later{OnPR: onPR, OnMerge: onMerge},
		})
	}
	return checked, ""
}

// checkAgain says why a job of a plan that a gate showed cannot start now, or it is empty.
func (p linkedPlan) checkAgain(planned []record.Trigger, place string) string {
	for index, job := range planned {
		here := fmt.Sprintf("%s %d", place, index+1)
		_, target, reason := p.target(job.Repo, job.Pipeline)
		if reason != "" {
			return here + ": " + reason
		}
		if err := target.CheckShown(job.Vars); err != nil {
			return fmt.Sprintf("%s: pipeline %q: %v", here, job.Pipeline, err)
		}
		if reason := p.checkAgain(job.Later.OnPR, here+" on_pr"); reason != "" {
			return reason
		}
		if reason := p.checkAgain(job.Later.OnMerge, here+" on_merge"); reason != "" {
			return reason
		}
	}
	return ""
}

// withDefaults gives the jobs as a gate shows them.
func withDefaults(fac *factory.Factory, planned []record.Trigger) ([]record.Trigger, error) {
	full := slices.Clone(planned)
	for index := range full {
		job := &full[index]
		target, ok := fac.Pipeline(job.Pipeline)
		if !ok {
			return nil, fmt.Errorf("pipeline %q does not exist", job.Pipeline)
		}
		var err error
		if job.Vars, err = target.ResolveVars(job.Vars); err != nil {
			return nil, fmt.Errorf("pipeline %q: %w", job.Pipeline, err)
		}
		job.Shown = true
		for _, later := range []*[]record.Trigger{&job.Later.OnPR, &job.Later.OnMerge} {
			if *later, err = withDefaults(fac, *later); err != nil {
				return nil, err
			}
		}
	}
	return full, nil
}

func (e *Engine) plannedFixed(ctx context.Context, fac *factory.Factory, parent record.Job, declared *runnerv1.Trigger) record.Trigger {
	target, _ := fac.Pipeline(declared.Pipeline)
	return record.Trigger{
		Pipeline: declared.Pipeline, Repo: parent.Repo, Prompt: e.Store.Request(ctx, parent),
		Vars: buildChildVars(parent.Vars, target, declared.Vars),
	}
}

func (e *Engine) fixedTrigger(ctx context.Context, fac *factory.Factory, parent record.Job, gate, step string, declared *runnerv1.Trigger) (record.Trigger, error) {
	if gate == "" {
		return e.plannedFixed(ctx, fac, parent, declared), nil
	}
	shown, reason, err := e.shownBy(ctx, parent.ID, gate, step, "")
	if err != nil {
		return record.Trigger{}, err
	}
	if reason != "" {
		return record.Trigger{Pipeline: declared.Pipeline, Repo: parent.Repo, Refused: reason}, nil
	}
	return shown.Jobs[0], nil
}

func (e *Engine) hasOnMerge(job record.Job) bool {
	if len(job.Later.OnMerge) > 0 {
		return true
	}
	fac := e.currentFactory()
	if fac == nil {
		return false
	}
	pipeline, ok := fac.Pipeline(job.Agent)
	return ok && len(pipeline.OnMerge) > 0
}

func (e *Engine) resolveOnMerge(ctx context.Context, fac *factory.Factory, parent record.Job, mergeSHA string) []record.Trigger {
	if parent.State == jobs.Cancelled || fac == nil {
		return nil
	}
	sha := strings.TrimSpace(mergeSHA)
	var pending []record.Trigger
	if parentPipeline, ok := fac.Pipeline(parent.Agent); ok && len(parentPipeline.OnMerge) > 0 {
		prompt := e.Store.Request(ctx, parent)
		parentURL := e.JobURL(parent.ID)
		for idx, spec := range parentPipeline.OnMerge {
			if !spec.Samples(parent.ID) {
				continue
			}
			targetPipeline, ok := fac.Pipeline(spec.Pipeline)
			if !ok {
				fmt.Fprintf(e.Log, "tsune: ignoring on_merge[%d] for job %s: target pipeline %q not found\n", idx, parent.ID, spec.Pipeline)
				continue
			}
			childVars := buildChildVars(parent.Vars, targetPipeline, spec.Vars)
			pending = append(pending, record.Trigger{
				SourceKey:   fmt.Sprintf("on_merge:%s:%d:%s", parent.ID, idx, spec.Pipeline),
				ParentJobID: parent.ID,
				Pipeline:    spec.Pipeline,
				Repo:        parent.Repo,
				Prompt:      prompt,
				Vars:        childVars,
				MergeSHA:    sha,
				SourceURL:   parentURL,
				CreatedBy:   record.OriginTrigger,
				ActsFor:     parent.ActsFor,
			})
		}
	}
	return append(pending, e.laterTriggers(ctx, fac, parent, &sha)...)
}

// Days may pass between the plan and laterTriggers, so it checks each
// repository and pipeline again.
func (e *Engine) laterTriggers(ctx context.Context, fac *factory.Factory, job record.Job, merged *string) []record.Trigger {
	if fac == nil {
		return nil
	}
	entries, event := job.Later.OnPR, "on_pr"
	if merged != nil {
		entries, event = job.Later.OnMerge, "on_merge"
	}
	if len(entries) == 0 {
		return nil
	}
	projects := map[string][]string{}
	jobURL := e.JobURL(job.ID)
	pending := make([]record.Trigger, 0, len(entries))
	for index, entry := range entries {
		home := entry.Home
		if home == "" {
			fmt.Fprintf(e.Log, "tsune: job %s: %s %d: no plan's repository to check %s against\n", job.ID, event, index+1, entry.Repo)
			continue
		}
		if _, read := projects[home]; !read {
			listed, err := e.homeProjectsOf(ctx, home)
			if err != nil {
				fmt.Fprintf(e.Log, "tsune: job %s starts no %s jobs: read the projects of %s: %v\n", job.ID, event, home, err)
				return nil
			}
			projects[home] = listed
		}
		if _, ok := linkedRepo(home, projects[home], entry.Repo); !ok {
			fmt.Fprintf(e.Log, "tsune: job %s: %s %d: %s is no longer %s nor a project whose home repository it is\n", job.ID, event, index+1, entry.Repo, home)
			continue
		}
		if _, ok := fac.Pipeline(entry.Pipeline); !ok {
			fmt.Fprintf(e.Log, "tsune: job %s: %s %d: pipeline %q no longer exists\n", job.ID, event, index+1, entry.Pipeline)
			continue
		}
		trigger := entry
		trigger.SourceKey = fmt.Sprintf("%s:%s:later:%d", event, job.ID, index)
		trigger.ParentJobID, trigger.SourceURL = job.ID, jobURL
		trigger.CreatedBy, trigger.ActsFor = record.OriginTrigger, job.ActsFor
		trigger.Vars = maps.Clone(entry.Vars)
		if merged != nil {
			trigger.MergeSHA = *merged
		}
		pending = append(pending, trigger)
	}
	return pending
}

func (e *Engine) homeProjectsOf(ctx context.Context, repo string) ([]string, error) {
	projects, err := e.projects(ctx)
	return projects.UsersOf(repo), err
}

func linkedRepo(parent string, projects []string, named string) (string, bool) {
	ref, err := forge.ParseRepo(named)
	if err != nil {
		return "", false
	}
	for _, each := range append([]string{parent}, projects...) {
		if strings.EqualFold(each, ref.String()) {
			return each, true
		}
	}
	return "", false
}

// failAt keeps no checkpoint, since one would resume past the step.
func failAt(step, reason string, completion *runnerv1.Completion) {
	completion.State = string(runs.Failed)
	completion.FailedStep = step
	completion.Error = reason
	if step != "" {
		completion.Error = fmt.Sprintf("step %s: %s", step, reason)
	}
	completion.Report = nil
	completion.GateStep, completion.GateDetails = "", ""
	completion.Checkpoint = nil
	completion.Triggers = nil
	for index := range completion.Stages {
		stage := &completion.Stages[index]
		if stage.Name == step {
			stage.State, stage.Error = string(runs.Failed), reason
		} else if stage.State == runnerv1.StageWaiting {
			stage.State = runnerv1.StageSkipped
		}
	}
}

// Nobody could approve such a pause, so its job would wait until someone
// cancels it.
func unapprovable(run record.Run, step string, gate *runnerv1.Gate, checkpoint *runnerv1.Checkpoint) (reason string) {
	switch {
	case step == "":
		return "the runner paused the run and named no gate step"
	case run.Head != "":
		return "a merge gate run cannot pause at a gate"
	case gate == nil:
		return "the runner paused at this step, which is not a gate of the pipeline"
	case checkpoint == nil:
		return "the runner paused at the gate and sent no checkpoint, so no run could go on after it"
	}
	return ""
}

func waitingGateStep(completion runnerv1.Completion) string {
	if completion.GateStep != "" {
		return completion.GateStep
	}
	if completion.Checkpoint != nil && completion.Checkpoint.FailedStep != "" {
		return completion.Checkpoint.FailedStep
	}
	for _, stage := range completion.Stages {
		if stage.State == runnerv1.StageWaiting {
			return stage.Name
		}
	}
	return ""
}
