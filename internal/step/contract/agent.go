package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Agent struct {
	Name string
	AgentOptions
	// Program's key in the agent file is command.
	Program string
	Args    []string
	Prompt  string
}

const fence = "---\n"

func SplitAgent(body string) (front, prompt string, err error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if !strings.HasPrefix(body, fence) {
		return "", "", errors.New("must start with --- YAML front matter that names its harness")
	}
	front, prompt, found := strings.Cut(strings.TrimPrefix(body, fence), "\n"+fence)
	if !found {
		front, found = strings.CutSuffix(strings.TrimPrefix(body, fence), "\n---")
		if !found {
			return "", "", errors.New("front matter is not closed with ---")
		}
	}
	return front, prompt, nil
}

func ParseAgent(name, body string) (Agent, error) {
	front, prompt, err := SplitAgent(body)
	if err != nil {
		return Agent{}, err
	}
	var settings agentFile
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(front)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&settings); err != nil && !errors.Is(err, io.EOF) {
		return Agent{}, fmt.Errorf("front matter: %w", err)
	}
	if _, ok := lookupHarness(settings.Harness); !ok {
		names := make([]string, 0, len(harnesses))
		for _, each := range harnesses {
			names = append(names, each.Name)
		}
		return Agent{}, unknownHarness(settings.Harness, names)
	}
	agent, err := NewAgent(name, agentFileOptions(settings), prompt)
	if err != nil {
		return Agent{}, err
	}
	agent.Program = settings.Command
	if known, _ := lookupHarness(settings.Harness); known.CommandRequired {
		command := strings.Fields(settings.Command)
		if len(command) == 0 {
			return Agent{}, fmt.Errorf("harness %s needs command:, the program that runs the agent and the arguments that make it speak ACP", known.Name)
		}
		agent.Harness, agent.Program = ACPHarness(filepath.Base(command[0])), command[0]
		if len(command) > 1 {
			agent.Args = command[1:]
		}
		if err := ValidateRunnerHarness(agent.Harness); err != nil {
			return Agent{}, fmt.Errorf("command: %w", err)
		}
	}
	return agent, nil
}

// NewAgent is an agent with no program of its own. One on a harness that NeedsCommand cannot run.
func NewAgent(name string, options AgentOptions, prompt string) (Agent, error) {
	if _, ok := lookupHarness(options.Harness); !ok {
		return Agent{}, unknownHarness(options.Harness, HarnessNames())
	}
	if err := validateForHarness(options); err != nil {
		return Agent{}, err
	}
	if strings.TrimSpace(prompt) == "" {
		return Agent{}, errors.New("the prompt after the front matter is empty")
	}
	return Agent{Name: name, AgentOptions: options, Prompt: strings.TrimSpace(prompt)}, nil
}

func unknownHarness(name string, known []string) error {
	return OptionError{Rule: "harness must be one of " + strings.Join(known, ", "), Value: name}
}
