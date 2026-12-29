package factory

import (
	"errors"
	"fmt"
	"iter"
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

func splitSkill(body string) (front string, err error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	end := -1
	if lines[0] == "---" {
		end = slices.Index(lines[1:], "---")
	}
	if end < 0 {
		return "", errors.New("has no front matter: open it with a --- line, then name and description, then a --- line")
	}
	return strings.Join(lines[1:end+1], "\n"), nil
}

// The text of an error that wraps errFrontMatter can quote the file.
var errFrontMatter = errors.New("front matter")

func ParseSkill(body string) (Skill, error) {
	text, err := splitSkill(body)
	if err != nil {
		return Skill{}, err
	}
	var front struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(text), &front); err != nil {
		return Skill{}, fmt.Errorf("%w: %w", errFrontMatter, err)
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
	names, err := listedNames(list, "skills", "testing")
	if err != nil {
		return nil, err
	}
	var skills []string
	for _, name := range names {
		if slices.Contains(skills, name) {
			continue
		}
		if _, ok := sources[skillFileOf(name)]; !ok || strings.Contains(name, "/") {
			return nil, fmt.Errorf("skill %q is not in %s/", name, skillsKind.directory)
		}
		skills = append(skills, name)
	}
	return skills, checkSkillsSize(skills, sources)
}

func skillFileOf(name string) string { return skillsKind.directory + "/" + name + "/SKILL.md" }

func checkSkillsSize(skills []string, sources map[string]string) error {
	total := 0
	for _, name := range skills {
		total += len(sources[skillFileOf(name)])
	}
	if total > maxStepSkills {
		return fmt.Errorf("the SKILL.md files of its skills are %d bytes together, and a step takes at most %d KiB", total, maxStepSkills>>10)
	}
	return nil
}

// FilesFor gives what a run of the pipeline carries. It has all agents, because
// a script can start one by a name that nobody can find before. It has each skill
// that the person's own pipeline names, because a step can read a skill of a step
// that a repository replaced.
func (f *Factory) FilesFor(pipeline Pipeline) map[string]string {
	files := maps.Clone(f.Files)
	steps := slices.Concat(pipeline.Steps, f.Pipelines[pipeline.Name].Steps)
	maps.DeleteFunc(files, func(file, _ string) bool {
		relative, ok := strings.CutPrefix(file, skillsKind.directory+"/")
		folder, _, _ := strings.Cut(relative, "/")
		return ok && !slices.ContainsFunc(steps, func(step runnerv1.Step) bool { return slices.Contains(step.Skills, folder) })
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
	folders := map[string]bool{}
	for name := range files {
		relative, ok := strings.CutPrefix(name, skillsKind.directory+"/")
		if !ok {
			continue
		}
		paths = append(paths, relative)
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
	inside := linkTargets(paths)
	for _, relative := range paths {
		if path.Ext(relative) == ".md" {
			body := files[skillsKind.directory+"/"+relative]
			for broken := range brokenLinks(relative, body, func(target string) bool { return inside[target] }) {
				place := fmt.Sprintf("%s:%d links to %s", where(relative), broken.line, broken.target)
				if broken.leaves {
					problems = append(problems, fmt.Errorf("%s, outside %s/: link only to files in it", place, skillsKind.directory))
				} else {
					problems = append(problems, fmt.Errorf("%s, which is not in %s/: fix the link or add the file", place, skillsKind.directory))
				}
			}
		}
	}
	return problems
}

// linkTargets are the files with these paths in skills/, and each folder around them.
func linkTargets(paths []string) map[string]bool {
	inside := map[string]bool{".": true}
	for _, relative := range paths {
		for directory := relative; !inside[directory]; directory = path.Dir(directory) {
			inside[directory] = true
		}
	}
	return inside
}

type brokenLink struct {
	line   int
	target string
	leaves bool
}

// brokenLinks gives one link at a time, because a stranger can write any number of them.
func brokenLinks(relative, body string, inside func(target string) bool) iter.Seq[brokenLink] {
	return func(yield func(brokenLink) bool) {
		fenced, number := false, 0
		for line := range strings.SplitSeq(body, "\n") {
			number++
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				continue
			}
			if fenced {
				continue
			}
			for written := range linksIn(codeSpan.ReplaceAllString(line, "")) {
				target, _, _ := strings.Cut(written, "#")
				if target == "" || scheme.MatchString(target) {
					continue
				}
				resolved := path.Join(path.Dir(relative), target)
				leaves := strings.HasPrefix(target, "/") || resolved == ".." || strings.HasPrefix(resolved, "../")
				if (leaves || !inside(resolved)) && !yield(brokenLink{number, written, leaves}) {
					return
				}
			}
		}
	}
}

func linksIn(line string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for {
			match := link.FindStringSubmatchIndex(line)
			if match == nil || !yield(line[match[2]:match[3]]) {
				return
			}
			line = line[match[1]:]
		}
	}
}

func where(relative string) string {
	if folder, file, nested := strings.Cut(relative, "/"); nested {
		return "skill " + folder + ": " + file
	}
	return skillsKind.directory + "/" + relative
}
