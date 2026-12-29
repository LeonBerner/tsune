package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/runner"
)

const (
	tsuneFolder    = ".tsune"
	fromRepository = "repository"
	fromPipeline   = "pipeline"
)

type setupRepository struct {
	Folder      string               `json:"folder"`
	Problems    []string             `json:"problems"`
	Pipelines   []repositoryPipeline `json:"pipelines"`
	hasFiles    bool
	hasWorkPart bool
}

type repositoryPipeline struct {
	Name     string            `json:"name"`
	Problems []string          `json:"problems"`
	Notes    []string          `json:"notes"`
	Steps    []repositoryStep  `json:"steps"`
	Limits   *repositoryLimits `json:"limits,omitempty"`
}

type repositoryStep struct {
	Name   string             `json:"name"`
	Origin string             `json:"origin"`
	Agent  *repositorySource  `json:"agent,omitempty"`
	Skills []repositorySource `json:"skills,omitempty"`
}

type repositorySource struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

// repositoryLimits leaves out each kind that has no limit.
type repositoryLimits struct {
	Tokens         *int64   `json:"tokens,omitempty"`
	USD            *float64 `json:"usd,omitempty"`
	TimeoutSeconds float64  `json:"timeoutSeconds,omitempty"`
	text           string
}

// checkRepository lays the files of a clone over each pipeline with a work part, as a job does.
func checkRepository(ctx context.Context, clone string, read setupRead) (*setupRepository, error) {
	answer := &setupRepository{Folder: filepath.Join(clone, tsuneFolder), Problems: []string{}, Pipelines: []repositoryPipeline{}}
	for _, pipeline := range read.loaded.Pipelines {
		answer.hasWorkPart = answer.hasWorkPart || len(pipeline.Work) > 0
	}
	if !answer.hasWorkPart {
		return answer, nil
	}
	disk, err := openClone(ctx, clone, tsuneFolder)
	if err != nil {
		return nil, err
	}
	defer disk.close()
	files := map[string]string{}
	for _, folder := range factory.RepositoryFolders() {
		found, err := disk.folder(ctx, tsuneFolder+"/"+folder)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil && !forge.IsPermanent(err) {
			return nil, err
		}
		if err != nil {
			// A link in place of .tsune/ is the same problem for each folder.
			if problem := termtext.VisibleControls(err.Error()); !slices.Contains(answer.Problems, problem) {
				answer.Problems = append(answer.Problems, problem)
			}
			continue
		}
		for name, content := range found {
			files[folder+"/"+name] = string(content)
		}
	}
	answer.hasFiles = len(files) > 0
	if len(answer.Problems) > 0 {
		return answer, nil
	}
	for _, name := range slices.Sorted(maps.Keys(read.loaded.Pipelines)) {
		if len(read.loaded.Pipelines[name].Work) == 0 {
			continue
		}
		shown := repositoryPipeline{Name: name, Problems: []string{}, Notes: []string{}, Steps: []repositoryStep{}}
		job, err := read.loaded.WithRepositoryFiles(name, files)
		if err != nil {
			shown.Problems = strings.Split(termtext.VisibleControls(err.Error()), "\n")
		} else {
			shown.fill(job, read.layers)
		}
		answer.Pipelines = append(answer.Pipelines, shown)
	}
	return answer, nil
}

func (p *repositoryPipeline) fill(job factory.JobFactory, layers factory.Layers) {
	p.Notes = append(p.Notes, job.Notes...)
	source := func(file factory.StepFile) repositorySource {
		if file.OfRepository {
			return repositorySource{file.Name, fromRepository}
		}
		return repositorySource{file.Name, string(layers.Origins[file.Path])}
	}
	for _, step := range job.Pipeline.Steps {
		shown := repositoryStep{Name: step.Name, Origin: fromPipeline}
		if slices.Contains(job.Pipeline.Work, step.Name) {
			if job.OwnSteps {
				shown.Origin = fromRepository
			}
			agent, skills := job.FilesOfWorkStep(step)
			from := source(agent)
			shown.Agent = &from
			for _, skill := range skills {
				shown.Skills = append(shown.Skills, source(skill))
			}
		}
		p.Steps = append(p.Steps, shown)
	}
	if job.OwnSteps {
		p.Limits = limitsOf(job.Limits)
	}
}

func limitsOf(limits factory.WorkLimits) *repositoryLimits {
	shown := &repositoryLimits{TimeoutSeconds: limits.Timeout.Seconds()}
	var parts []string
	if !limits.Budget.IsZero() {
		shown.Tokens, shown.USD = limits.Budget.Tokens, limits.Budget.USD
		parts = append(parts, limits.Budget.String())
	}
	if limits.Timeout > 0 {
		parts = append(parts, shortTime(limits.Timeout))
	}
	shown.text = strings.Join(parts, ", ")
	return shown
}

// problem is nil if a job on each pipeline would start.
func (r *setupRepository) problem() error {
	lines := slices.Clone(r.Problems)
	for _, pipeline := range r.Pipelines {
		for _, problem := range pipeline.Problems {
			lines = append(lines, "pipeline "+pipeline.Name+": "+problem)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return &runner.RuntimeError{Cause: errors.New("a job would fail:\n" + strings.Join(lines, "\n"))}
}

func (r *setupRepository) text() string {
	folder := termtext.VisibleControls(r.Folder)
	if !r.hasWorkPart {
		return "\nNone of your pipelines has a work part, so no job will use a file of the repository.\n"
	}
	if !r.hasFiles && len(r.Problems) == 0 {
		return "\n" + folder + " has no agents, skills or pipelines, so each job uses only your own files.\n" +
			"A file that git ignores does not count.\n"
	}
	var text strings.Builder
	fmt.Fprintf(&text, "\nThe agents, skills and pipelines in %s, as they are on the disk now.\n"+
		"A job reads them from the default branch, so a change counts after its merge.\n", folder)
	if len(r.Problems) > 0 {
		return text.String()
	}
	for _, pipeline := range r.Pipelines {
		text.WriteString("\n")
		pipeline.write(&text)
	}
	return text.String()
}

func (p repositoryPipeline) write(text *strings.Builder) {
	if len(p.Problems) > 0 {
		fmt.Fprintf(text, "Pipeline %s: a job would fail\n", p.Name)
		return
	}
	fmt.Fprintf(text, "Pipeline %s\n", p.Name)
	type row struct{ what, origin string }
	var rows []row
	width := 0
	add := func(what, origin string) {
		if origin == fromPipeline {
			origin = "your pipeline"
		}
		rows, width = append(rows, row{what, origin}), max(width, len(what))
	}
	for _, step := range p.Steps {
		add(step.Name, step.Origin)
		if step.Agent != nil {
			add("  agent "+step.Agent.Name, step.Agent.Origin)
		}
		for _, skill := range step.Skills {
			add("  skill "+skill.Name, skill.Origin)
		}
	}
	for _, each := range rows {
		fmt.Fprintf(text, "  %-*s  %s\n", width, each.what, each.origin)
	}
	if p.Limits != nil {
		limits := "no limit"
		if p.Limits.text != "" {
			limits = "these limits: " + p.Limits.text
		}
		fmt.Fprintf(text, "  In each run, the steps of the repository share %s\n", limits)
	}
	if len(p.Notes) > 0 {
		text.WriteString("  Notes\n")
		for _, note := range p.Notes {
			text.WriteString("    " + note + "\n")
		}
	}
}
