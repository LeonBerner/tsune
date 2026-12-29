package factory

import (
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	maxRepositoryName = 100
	maxRepositoryPath = 1024
)

// repository has the files of a repository by what they define. All paths are sorted.
type repository struct {
	files     map[string]string
	agents    map[string]string
	skills    map[string][]string
	pipelines map[string]string
	unread    []string
	targets   map[string]bool
}

func newRepository(files map[string]string) *repository {
	read := &repository{files: files, agents: map[string]string{}, skills: map[string][]string{}, pipelines: map[string]string{}}
	var linkable []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		directory, rest, _ := strings.Cut(file, "/")
		if !slices.Contains([]string{agentsKind.directory, pipelinesKind.directory, skillsKind.directory}, directory) || leftOut(file) || inHiddenFolder(file) {
			continue
		}
		switch kind, _ := kindOf(file); kind {
		case agentsKind:
			read.agents[strings.TrimSuffix(rest, ".md")] = file
		case pipelinesKind:
			read.pipelines[strings.TrimSuffix(rest, ".yaml")] = file
		case skillsKind:
			folder, _, _ := strings.Cut(rest, "/")
			read.skills[folder] = append(read.skills[folder], file)
			if len(file) <= maxRepositoryPath {
				linkable = append(linkable, rest)
			}
		default:
			read.unread = append(read.unread, file)
		}
	}
	read.targets = linkTargets(linkable)
	return read
}

func inHiddenFolder(file string) bool {
	return slices.ContainsFunc(strings.Split(file, "/"), func(name string) bool {
		return strings.HasPrefix(name, ".") && name != "." && name != ".."
	})
}

// nameProblem is about a name that a repository gives or uses, and is empty for a good one.
func nameProblem(name string) string {
	if problem := lengthProblem(name); problem != "" || ValidName(name) {
		return problem
	}
	return "the name " + shown(name) + " must have only letters, digits, - and _, and start with a letter or a digit"
}

func skillNameProblem(name string) string {
	if problem := lengthProblem(name); problem != "" || !strings.Contains(name, "/") && runnerv1.FilePath.MatchString(skillFileOf(name)) {
		return problem
	}
	return "the name " + shown(name) + " of a skill must have only letters, digits, dots, - and _, and start with a letter or a digit"
}

func lengthProblem(name string) string {
	if utf8.RuneCountInString(name) > maxRepositoryName {
		return "the name " + shown(name) + " has more than 100 characters"
	}
	return ""
}

func (r *repository) agent(name string, found *findings) contract.Agent {
	file := ofRepository(r.agents[name])
	if problem := nameProblem(name); problem != "" {
		found.add("%s: %s", file, problem)
		return contract.Agent{}
	}
	front, prompt, err := contract.SplitAgent(r.files[r.agents[name]])
	if err != nil {
		found.add("%s: %s", file, withoutValues(err))
		return contract.Agent{}
	}
	var settings repositoryAgentYAML
	if problems := decodeRepositoryYAML(front, 1, &settings); len(problems) > 0 {
		for _, problem := range problems {
			found.add("%s: %s", file, problem)
		}
		return contract.Agent{}
	}
	if contract.NeedsCommand(settings.Harness) {
		found.add("%s: %s", file, noProgram)
		return contract.Agent{}
	}
	options := contract.AgentOptions{Harness: settings.Harness, Model: settings.Model, Effort: settings.Effort, Advisor: settings.Advisor}
	agent, err := contract.NewAgent(name, options, prompt)
	if err != nil {
		found.add("%s: %s", file, withoutValues(err))
	}
	return agent
}

const noProgram = "a repository cannot use the harness acp, because it runs a program that the repository would name"

func skillProblems(folder, body string) []string {
	front, err := splitSkill(body)
	if err != nil {
		return []string{withoutValues(err)}
	}
	if problems := checkPlainYAML(front, 1); len(problems) > 0 {
		return problems
	}
	skill, err := ParseSkill(body)
	if err != nil {
		return []string{withoutValues(err)}
	}
	if skill.Name != folder {
		return []string{"the name in the front matter is not the name of the folder, so make them match"}
	}
	return nil
}

// checkSkill takes the link targets of the person, because a skill can link to another one of either level.
func (r *repository) checkSkill(folder string, ofPerson map[string]bool, found *findings) {
	if problem := skillNameProblem(folder); problem != "" {
		found.add("%s: %s", ofRepository(skillsKind.directory+"/"+folder), problem)
		return
	}
	if body, ok := r.files[skillFileOf(folder)]; !ok {
		found.add("%s: the skill has no SKILL.md", ofRepository(skillsKind.directory+"/"+folder))
	} else {
		for _, problem := range skillProblems(folder, body) {
			found.add("%s: %s", ofRepository(skillFileOf(folder)), problem)
		}
	}
	inside := func(target string) bool {
		own := target == folder || strings.HasPrefix(target, folder+"/")
		return r.targets[target] || !own && ofPerson[target]
	}
	folded := map[string]string{}
	for _, file := range r.skills[folder] {
		if len(file) > maxRepositoryPath || !runnerv1.FilePath.MatchString(file) {
			found.add("%s: the path must have at most %d characters, and each name in it only letters, digits, dots, - and _, with a letter or a digit first", ofRepository(file), maxRepositoryPath)
			continue
		}
		if other, taken := folded[strings.ToLower(file)]; taken {
			found.add("%s and %s differ only in case: rename or remove one of them", ofRepository(other), ofRepository(file))
		}
		folded[strings.ToLower(file)] = file
		if path.Ext(file) != ".md" {
			continue
		}
		for _, broken := range brokenLinks(strings.TrimPrefix(file, skillsKind.directory+"/"), r.files[file], inside) {
			if broken.leaves {
				found.add("%s: line %d has a link that leaves %s/: link only to files in it", ofRepository(file), broken.line, skillsKind.directory)
			} else {
				found.add("%s: line %d has a link to a file that is not in %s/: fix the link or add the file", ofRepository(file), broken.line, skillsKind.directory)
			}
		}
	}
}
