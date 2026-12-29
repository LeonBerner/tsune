package factory

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/platform/markdown"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const maxCarriedBytes = 1 << 20

// workFiller fills the work part of one pipeline for one job. Its problems are in found.
type workFiller struct {
	factory      *Factory
	person       Pipeline
	personSkills map[string]bool
	personLinks  map[string]bool
	repository   *repository
	usedAgents   map[string]bool
	usedSkills   map[string]bool
	found        findings
}

func newWorkFiller(f *Factory, person Pipeline, files map[string]string) *workFiller {
	w := &workFiller{factory: f, person: person, personSkills: map[string]bool{}, repository: newRepository(files), usedAgents: map[string]bool{}, usedSkills: map[string]bool{}}
	var links []string
	for file := range f.Files {
		if relative, ok := strings.CutPrefix(file, skillsKind.directory+"/"); ok {
			folder, _, _ := strings.Cut(relative, "/")
			links = append(links, relative)
			w.personSkills[folder] = true
		}
	}
	w.personLinks = linkTargets(links)
	return w
}

func (w *workFiller) hasAgent(name string) bool {
	_, ofPerson := w.factory.Agents[name]
	return ofPerson || w.repository.agents[name] != ""
}

func (w *workFiller) hasSkill(name string) bool {
	return w.personSkills[name] || w.repository.skills[name] != nil
}

// job is only complete if it adds nothing to found.
func (w *workFiller) job() JobFactory {
	job := JobFactory{Pipeline: w.person, Files: map[string]string{}}
	job.Pipeline.Work = slices.Clone(w.person.Work)
	job.Pipeline.Steps = slices.Clone(w.person.Steps)
	job.Pipeline.SendBackTo = maps.Clone(w.person.SendBackTo)
	if len(w.person.Work) == 0 {
		return job
	}
	first := slices.IndexFunc(w.person.Steps, func(step runnerv1.Step) bool { return step.Name == w.person.Work[0] })
	steps := slices.Clone(w.person.Steps[first : first+len(w.person.Work)])
	for i := range steps {
		steps[i].AgentOptions = w.person.workOptions[steps[i].Name]
	}
	file, replaces := w.repository.pipelines[w.person.Name]
	if replaces {
		if steps = w.repositorySteps(w.person, &w.found); w.found.first != nil {
			return job
		}
	}
	agents := w.takeAgents(steps)
	w.checkSkills(steps)
	if w.found.first != nil {
		return job
	}
	for i := range steps {
		steps[i].AgentOptions = w.optionsOf(steps[i], agents, file)
	}
	w.checkSkillsSizes(steps, file)
	w.carry(job.Files)
	if err := checkRepositorySize("the files of the repository that a run uses", job.Files, maxCarriedBytes); err != nil {
		w.found.add("%s", err)
	}
	if replaces {
		job.OwnSteps = true
		job.Limits = w.share(steps)
		job.Pipeline.Work = nil
		for _, step := range steps {
			job.Pipeline.Work = append(job.Pipeline.Work, step.Name)
		}
		for gate, target := range job.Pipeline.SendBackTo {
			if slices.Contains(w.person.Work, target) {
				job.Pipeline.SendBackTo[gate] = steps[0].Name
			}
		}
	}
	if replaces || len(agents) > 0 {
		// The steps have all options already. Here, those of the pipeline would win over an agent of the repository. Those
		// of the agent would come back after another harness dropped them.
		job.Pipeline.AgentOptions = contract.AgentOptions{}
		for name, agent := range agents {
			agent.AgentOptions = contract.AgentOptions{Harness: agent.Harness}
			agents[name] = agent
		}
		job.Pipeline.repositoryAgents = agents
	}
	job.Pipeline.Steps = slices.Concat(w.person.Steps[:first], steps, w.person.Steps[first+len(w.person.Work):])
	return job
}

func agentOf(step runnerv1.Step) string { return strings.TrimPrefix(step.Run, agentStep) }

func agentFileOf(name string) string { return agentsKind.directory + "/" + name + ".md" }

func (w *workFiller) takeAgents(steps []runnerv1.Step) map[string]contract.Agent {
	agents := map[string]contract.Agent{}
	cases := casesOf(w.repository.agents, w.factory.Agents)
	for _, step := range steps {
		name := agentOf(step)
		if w.usedAgents[name] {
			continue
		}
		w.usedAgents[name] = true
		if other, ok := cases.other(name); ok {
			w.sameButForCase(name, other, func(name string) (string, bool) {
				return agentFileOf(name), w.repository.agents[name] != ""
			})
		} else if w.repository.agents[name] != "" {
			agents[name] = w.repository.agent(name, &w.found)
		}
	}
	return agents
}

func (w *workFiller) checkSkills(steps []runnerv1.Step) {
	cases := casesOf(w.repository.skills, w.personSkills)
	for _, step := range steps {
		for _, name := range step.Skills {
			if w.usedSkills[name] {
				continue
			}
			w.usedSkills[name] = true
			if other, ok := cases.other(name); ok {
				w.sameButForCase(name, other, func(name string) (string, bool) {
					return skillsKind.directory + "/" + name, w.repository.skills[name] != nil
				})
			} else if w.repository.skills[name] != nil {
				w.repository.checkSkill(name, w.personLinks, &w.found)
			}
		}
	}
}

// cases has at most two names for each name in lower case, which is enough to find another one.
type cases map[string][]string

func casesOf[A, B any](ofRepository map[string]A, ofPerson map[string]B) cases {
	found := cases{}
	for _, names := range [][]string{slices.Sorted(maps.Keys(ofRepository)), slices.Sorted(maps.Keys(ofPerson))} {
		for _, name := range names {
			folded := strings.ToLower(name)
			if len(found[folded]) < 2 && !slices.Contains(found[folded], name) {
				found[folded] = append(found[folded], name)
			}
		}
	}
	return found
}

func (c cases) other(name string) (string, bool) {
	for _, other := range c[strings.ToLower(name)] {
		if other != name {
			return other, true
		}
	}
	return "", false
}

func (w *workFiller) sameButForCase(name, other string, place func(name string) (file string, ofRepository bool)) {
	text := func(name string) string {
		file, ours := place(name)
		if ours {
			return ofRepository(file)
		}
		return markdown.Code(file) + " of the factory"
	}
	w.found.add("%s and %s differ only in case, and the job uses one of them: rename one", text(name), text(other))
}

// optionsOf joins what each place sets, from the lowest one to the step. The agent file of a person stays below all
// of them, so it is not in here. The pipeline file of the repository is empty if the step is one of the person.
func (w *workFiller) optionsOf(step runnerv1.Step, agents map[string]contract.Agent, file string) contract.AgentOptions {
	name := agentOf(step)
	agent, ours := agents[name]
	options := w.person.AgentOptions
	forHarnessOfPerson := ours
	if step.Harness != "" {
		forHarnessOfPerson = file != ""
	}
	if forHarnessOfPerson {
		options.Harness = cmp.Or(options.Harness, w.harnessOfPerson())
	}
	if ours {
		options = contract.MergeAgentOptions(options, agent.AgentOptions)
	} else {
		agent = w.factory.Agents[name]
	}
	options = contract.MergeAgentOptions(options, step.AgentOptions)
	if _, err := agent.WithOptions(options); err != nil {
		if file == "" {
			file = w.repository.agents[name]
		}
		w.found.add("%s: step %s: agent %s: %s", ofRepository(file), markdown.Code(step.Name), markdown.Code(name), withoutValues(err))
	}
	return options
}

// harnessOfPerson is empty if the work steps that take the options at the top of the pipeline have more than one harness.
// A step that names its own harness takes none of them.
func (w *workFiller) harnessOfPerson() string {
	var harness string
	for _, step := range w.person.Steps {
		if !slices.Contains(w.person.Work, step.Name) || w.person.workOptions[step.Name].Harness != "" {
			continue
		}
		own := w.factory.Agents[agentOf(step)].Harness
		if harness != "" && own != harness {
			return ""
		}
		harness = own
	}
	return harness
}

func (w *workFiller) checkSkillsSizes(steps []runnerv1.Step, file string) {
	for _, step := range steps {
		texts := map[string]string{}
		largest := ""
		for _, skill := range step.Skills {
			main := skillFileOf(skill)
			if w.repository.skills[skill] == nil {
				texts[main] = w.factory.Files[main]
				continue
			}
			texts[main] = w.repository.files[main]
			if largest == "" || len(texts[main]) > len(texts[largest]) {
				largest = main
			}
		}
		err := checkSkillsSize(step.Skills, texts)
		switch {
		case err == nil:
		case file == "":
			w.found.add("%s: step %s: %s", ofRepository(largest), markdown.Code(step.Name), err)
		case largest == "":
			w.found.add("%s: step %s: %s", ofRepository(file), markdown.Code(step.Name), err)
		default:
			w.found.add("%s: step %s: %s. The largest one of the repository is %s", ofRepository(file), markdown.Code(step.Name), err, ofRepository(largest))
		}
	}
}

func (w *workFiller) carry(files map[string]string) {
	for name := range w.usedAgents {
		if file, ok := w.repository.agents[name]; ok {
			files[file] = w.repository.files[file]
		}
	}
	for name := range w.usedSkills {
		for _, file := range w.repository.skills[name] {
			files[file] = w.repository.files[file]
		}
	}
}
