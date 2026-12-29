package factory

import (
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/platform/markdown"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const maxRepositorySteps = 10

// repositorySteps reads the steps that take the place of the work part of the pipeline. Their options are only what they
// set themselves.
func (w *workFiller) repositorySteps(pipeline Pipeline, found *findings) []runnerv1.Step {
	file := w.repository.pipelines[pipeline.Name]
	add := func(format string, args ...any) {
		found.add("%s: "+format, append([]any{ofRepository(file)}, args...)...)
	}
	var settings repositoryPipelineYAML
	if problems := decodeRepositoryYAML(w.repository.files[file], 0, pipelineKeys, &settings); len(problems) > 0 {
		for _, problem := range problems {
			add("%s", problem)
		}
		return nil
	}
	switch count := len(settings.Steps); {
	case count == 0:
		add("give it at least one step under steps:")
		return nil
	case count > maxRepositorySteps:
		add("it has %d steps, and a repository can have at most %d", count, maxRepositorySteps)
		return nil
	}
	taken := map[string]string{checkoutStep: "this name is only for the step that fetches the code"}
	for _, step := range pipeline.Steps {
		if !slices.Contains(pipeline.Work, step.Name) {
			taken[strings.ToLower(step.Name)] = "a step outside the work part has this name"
		}
	}
	steps := make([]runnerv1.Step, 0, len(settings.Steps))
	for i, written := range settings.Steps {
		if written.Name == "" {
			add("step %d has no name", i+1)
			continue
		}
		if problem := nameProblem(written.Name); problem != "" {
			add("step %d: %s", i+1, problem)
			continue
		}
		problem := func(text string) { add("step %s: %s", markdown.Code(written.Name), text) }
		if reason, ok := taken[strings.ToLower(written.Name)]; ok {
			problem(reason)
		}
		taken[strings.ToLower(written.Name)] = "another step of the file has this name, also if they differ in case"
		steps = append(steps, runnerv1.Step{
			Name:         written.Name,
			Run:          agentStep + written.checkedAgent(w.hasAgent, problem),
			AgentOptions: written.checkedOptions(problem),
			Skills:       written.checkedSkills(w.hasSkill, problem),
		})
	}
	return steps
}

func (s repositoryStepYAML) checkedAgent(exists func(string) bool, problem func(string)) string {
	if s.Agent == "" {
		problem("give it an agent")
	} else if wrong := nameProblem(s.Agent); wrong != "" {
		problem("agent: " + wrong)
	} else if !exists(s.Agent) {
		problem("agent " + markdown.Code(s.Agent) + " is not in agents/ of the repository or of the factory")
	}
	return s.Agent
}

func (s repositoryStepYAML) checkedOptions(problem func(string)) contract.AgentOptions {
	options, err := checkedOptions(contract.AgentOptions{Harness: s.Harness, Model: s.Model, Effort: s.Effort, Advisor: s.Advisor})
	if contract.NeedsCommand(options.Harness) {
		problem(noProgram)
	} else if err != nil {
		problem(withoutValues(err))
	}
	return options
}

func (s repositoryStepYAML) checkedSkills(exists func(string) bool, problem func(string)) []string {
	if s.Skills.IsZero() {
		return nil
	}
	names, err := listedNames(&s.Skills, "skills", "testing")
	if err != nil {
		problem(err.Error())
		return nil
	}
	var skills []string
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if wrong := skillNameProblem(name); wrong != "" {
			problem("skills: " + wrong)
		} else if !exists(name) {
			problem("skill " + markdown.Code(name) + " is not in skills/ of the repository or of the factory")
		}
		skills = append(skills, name)
	}
	return skills
}
