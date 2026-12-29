package factory

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/platform/markdown"
	"github.com/LeonBerner/tsune/internal/strictyaml"
	"go.yaml.in/yaml/v3"
)

// The keys that a repository can use. Each other key is closed, also one that the loader learns later.
type (
	repositoryPipelineYAML struct {
		Steps []repositoryStepYAML `yaml:"steps"`
	}
	repositoryStepYAML struct {
		Name    string    `yaml:"name"`
		Agent   string    `yaml:"agent"`
		Skills  yaml.Node `yaml:"skills"`
		Harness string    `yaml:"harness"`
		Model   string    `yaml:"model"`
		Effort  string    `yaml:"effort"`
		Advisor string    `yaml:"advisor"`
	}
	repositoryAgentYAML struct {
		Harness string `yaml:"harness"`
		Model   string `yaml:"model"`
		Effort  string `yaml:"effort"`
		Advisor string `yaml:"advisor"`
	}
)

// fileKeys tells a key that is closed to a repository from one that no such file has.
type fileKeys struct {
	file   string
	closed []string
	open   string
}

var (
	pipelineKeys = fileKeys{
		file:   "pipeline",
		closed: slices.Concat(keysOf[pipelineYAML](), keysOf[stepYAML]()),
		open:   listedKeys(keysOf[repositoryPipelineYAML]()) + ", and in a step " + listedKeys(keysOf[repositoryStepYAML]()),
	}
	agentKeys = fileKeys{file: "agent", closed: []string{"command"}, open: listedKeys(keysOf[repositoryAgentYAML]())}
)

func keysOf[T any]() []string { return yamlKeys(reflect.TypeFor[T]()) }

func yamlKeys(of reflect.Type) []string {
	var keys []string
	for i := range of.NumField() {
		field := of.Field(i)
		if key, option, _ := strings.Cut(field.Tag.Get("yaml"), ","); option == "inline" {
			keys = append(keys, yamlKeys(field.Type)...)
		} else {
			keys = append(keys, key)
		}
	}
	return keys
}

func listedKeys(keys []string) string {
	last := markdown.Code(keys[len(keys)-1])
	if len(keys) == 1 {
		return last
	}
	return "`" + strings.Join(keys[:len(keys)-1], "`, `") + "` and " + last
}

func (k fileKeys) refuse(key string) string {
	if slices.Contains(k.closed, key) {
		return "a repository cannot use the key " + markdown.Code(key) + " here"
	}
	return "no " + k.file + " has the key " + markdown.Code(key) + ". A repository can use " + k.open
}

const (
	maxYAMLBytes = 64 << 10
	// The YAML library compares each key of a mapping with each other one.
	maxYAMLKeys = 100
	// The deepest file that a repository can need is a list of skills in a step.
	maxYAMLDepth = 10
)

// decodeRepositoryYAML gives problems that show keys but no value. linesBefore is the number of lines of the file
// before body.
func decodeRepositoryYAML(body string, linesBefore int, keys fileKeys, target any) []string {
	if problems := checkPlainYAML(body, linesBefore); len(problems) > 0 {
		return problems
	}
	if err := strictyaml.Decode("", []byte(body), target); err != nil {
		return yamlProblems(err, linesBefore, keys)
	}
	return nil
}

func checkPlainYAML(body string, linesBefore int) []string {
	if len(body) > maxYAMLBytes {
		return []string{fmt.Sprintf("the YAML must have at most %d KiB", maxYAMLBytes>>10)}
	}
	var document yaml.Node
	if err := strictyaml.Decode("", []byte(body), &document); err != nil {
		return yamlProblems(err, linesBefore, fileKeys{})
	}
	if problem := notPlain(&document, linesBefore, 0); problem != "" {
		return []string{problem}
	}
	return nil
}

func yamlProblems(err error, linesBefore int, keys fileKeys) []string {
	refused, ok := errors.AsType[*strictyaml.Error](err)
	if !ok || errors.Is(err, strictyaml.ErrDocuments) {
		return []string{strictyaml.ErrDocuments.Error()}
	}
	var problems []string
	for _, problem := range refused.Problems {
		line := problem.Line + linesBefore
		switch {
		case problem.Twice:
			problems = append(problems, fmt.Sprintf("line %d: the key %s is there twice", line, markdown.Code(problem.Key)))
		case problem.Key != "":
			problems = append(problems, fmt.Sprintf("line %d: %s", line, keys.refuse(problem.Key)))
		case problem.Line > 0:
			problems = append(problems, fmt.Sprintf("line %d: this is not valid YAML, or a value has the wrong form", line))
		default:
			problems = append(problems, "this is not valid YAML")
		}
	}
	return problems
}

// notPlain finds what can hide a key or a value from a reader, such as an alias, a merge key or a tag.
// It does not follow an alias, so it visits each node once.
func notPlain(node *yaml.Node, linesBefore, depth int) string {
	line := node.Line + linesBefore
	switch {
	case depth > maxYAMLDepth:
		return fmt.Sprintf("line %d: this is nested too deep", line)
	case node.Kind == yaml.AliasNode:
		return fmt.Sprintf("line %d: a repository cannot use an alias, so write the value here", line)
	case node.Style&yaml.TaggedStyle != 0:
		return fmt.Sprintf("line %d: a repository cannot use a tag, so remove it", line)
	case node.Kind == yaml.MappingNode && len(node.Content) > 2*maxYAMLKeys:
		return fmt.Sprintf("line %d: this has more than %d keys", line, maxYAMLKeys)
	}
	for i, child := range node.Content {
		isKey := node.Kind == yaml.MappingNode && i%2 == 0
		if isKey && child.Kind == yaml.ScalarNode && (child.ShortTag() != "!!str" || child.Style&yaml.TaggedStyle != 0) {
			return fmt.Sprintf("line %d: the key %s is not a plain word", child.Line+linesBefore, markdown.Code(child.Value))
		}
		if isKey && child.Kind != yaml.ScalarNode && child.Kind != yaml.AliasNode {
			return fmt.Sprintf("line %d: a key is not a plain word", child.Line+linesBefore)
		}
		if problem := notPlain(child, linesBefore, depth+1); problem != "" {
			return problem
		}
	}
	return ""
}
