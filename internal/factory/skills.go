package factory

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"go.yaml.in/yaml/v3"
)

// The instructions of an agent are one argument of its harness, and Linux takes
// at most 128 KiB in one.
const maxStepSkills = 64 << 10

type Skill struct {
	Name        string
	Description string
}

func ParseSkill(body string) (Skill, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	end := -1
	if lines[0] == "---" {
		end = slices.Index(lines[1:], "---")
	}
	if end < 0 {
		return Skill{}, errors.New("has no front matter: open it with a --- line, then name and description, then a --- line")
	}
	var front struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end+1], "\n")), &front); err != nil {
		return Skill{}, fmt.Errorf("front matter: %w", err)
	}
	skill := Skill{Name: strings.TrimSpace(front.Name), Description: strings.Join(strings.Fields(front.Description), " ")}
	switch {
	case skill.Name == "":
		return Skill{}, errors.New("front matter has no name: give it the name of the skill's folder")
	case skill.Description == "":
		return Skill{}, errors.New("front matter has no description: say what the skill does and when to use it")
	}
	return skill, nil
}

// stepSkills gives each name once, at its first place.
func stepSkills(list *yaml.Node, sources map[string]string) ([]string, error) {
	var names []*string
	if err := list.Decode(&names); err != nil {
		return nil, fmt.Errorf("line %d: skills must be a list of names, such as [testing]", list.Line)
	}
	if names == nil {
		return nil, errors.New("skills has no value: write skills: [] for none")
	}
	var skills []string
	total := 0
	for _, item := range names {
		if item == nil {
			return nil, errors.New("skills has an item with no value: write a name or remove the item")
		}
		name := *item
		if slices.Contains(skills, name) {
			continue
		}
		body, ok := sources[skillsKind.directory+"/"+name+"/SKILL.md"]
		if !ok || strings.Contains(name, "/") {
			return nil, fmt.Errorf("skill %q is not in %s/", name, skillsKind.directory)
		}
		skills = append(skills, name)
		total += len(body)
	}
	if total > maxStepSkills {
		return nil, fmt.Errorf("the SKILL.md files of its skills are %d bytes together, and a step takes at most %d KiB", total, maxStepSkills>>10)
	}
	return skills, nil
}

// FilesFor gives what a run of the pipeline carries. It has all agents, because
// a script can start one by a name that nobody can find before.
func (f *Factory) FilesFor(pipeline Pipeline) map[string]string {
	files := maps.Clone(f.Files)
	maps.DeleteFunc(files, func(file, _ string) bool {
		relative, ok := strings.CutPrefix(file, skillsKind.directory+"/")
		folder, _, _ := strings.Cut(relative, "/")
		return ok && !slices.ContainsFunc(pipeline.Steps, func(step runnerv1.Step) bool { return slices.Contains(step.Skills, folder) })
	})
	return files
}

var (
	link     = regexp.MustCompile(`\[[^\]]*\]\(\s*([^)\s]+)(?:\s+"[^"]*")?\s*\)`)
	codeSpan = regexp.MustCompile("``.*?``|`[^`]*`")
	scheme   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// CheckSkills refuses a relative link that leaves skills/. It accepts one to
// another skill, whose files a run has only if its pipeline names that skill too.
func CheckSkills(files map[string]string) []error {
	var paths []string
	inside := map[string]bool{".": true}
	folders := map[string]bool{}
	for name := range files {
		relative, ok := strings.CutPrefix(name, skillsKind.directory+"/")
		if !ok {
			continue
		}
		paths = append(paths, relative)
		for directory := relative; directory != "."; directory = path.Dir(directory) {
			inside[directory] = true
		}
		if folder, _, nested := strings.Cut(relative, "/"); nested {
			folders[folder] = true
		}
	}
	var problems []error
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		body, ok := files[skillsKind.directory+"/"+folder+"/SKILL.md"]
		if !ok {
			problems = append(problems, fmt.Errorf("skill %s: has no SKILL.md", folder))
			continue
		}
		skill, err := ParseSkill(body)
		switch {
		case err != nil:
			problems = append(problems, fmt.Errorf("skill %s: SKILL.md: %w", folder, err))
		case skill.Name != folder:
			problems = append(problems, fmt.Errorf("skill %s: SKILL.md names the skill %q: a harness installs a skill by its folder, so make them match", folder, skill.Name))
		}
	}
	slices.Sort(paths)
	for _, relative := range paths {
		if path.Ext(relative) == ".md" {
			problems = append(problems, checkLinks(relative, files[skillsKind.directory+"/"+relative], inside)...)
		}
	}
	return problems
}

func checkLinks(relative, body string, inside map[string]bool) []error {
	var problems []error
	fenced := false
	for i, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, match := range link.FindAllStringSubmatch(codeSpan.ReplaceAllString(line, ""), -1) {
			target, _, _ := strings.Cut(match[1], "#")
			if target == "" || scheme.MatchString(target) {
				continue
			}
			resolved := path.Join(path.Dir(relative), target)
			switch {
			case strings.HasPrefix(target, "/") || resolved == ".." || strings.HasPrefix(resolved, "../"):
				problems = append(problems, fmt.Errorf("%s:%d links to %s, outside %s/: link only to files in it", where(relative), i+1, match[1], skillsKind.directory))
			case !inside[resolved]:
				problems = append(problems, fmt.Errorf("%s:%d links to %s, which is not in %s/: fix the link or add the file", where(relative), i+1, match[1], skillsKind.directory))
			}
		}
	}
	return problems
}

func where(relative string) string {
	if folder, file, nested := strings.Cut(relative, "/"); nested {
		return "skill " + folder + ": " + file
	}
	return skillsKind.directory + "/" + relative
}
