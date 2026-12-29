package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// agentFiles finds the agents and the skills that a step can use. This is the one place that knows where a step looks.
type agentFiles struct {
	control string
	// workStep says that the step looks in the repository files first.
	workStep bool
}

func agentFilesOf(control string) agentFiles {
	return agentFiles{control: control, workStep: os.Getenv(contract.RepositoryWorkEnv) != ""}
}

type foundFile struct {
	folder       string
	body         string
	ofRepository bool
}

// read looks for whole, an agent or the folder of a skill, and reads main of it. So no skill mixes the files of two
// places.
func (f agentFiles) read(whole, main string) (foundFile, error) {
	// The name can be an argument of tsune agent, and it must not lead to a file in another place.
	if !runnerv1.FilePath.MatchString(main) {
		return foundFile{}, fmt.Errorf("invalid file name %q", main)
	}
	found := foundFile{folder: f.control}
	if f.workStep {
		repository := filepath.Join(f.control, contract.RepositoryFolder)
		if _, err := os.Lstat(filepath.Join(repository, whole)); err == nil {
			found = foundFile{folder: repository, ofRepository: true}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return foundFile{}, err
		}
	}
	body, err := os.ReadFile(filepath.Join(found.folder, main))
	found.body = string(body)
	return found, err
}

func (f agentFiles) agent(name string) (agent contract.Agent, ofRepository bool, err error) {
	file := "agents/" + name + ".md"
	found, err := f.read(file, file)
	if err != nil {
		places := "the factory's agents/"
		if f.workStep {
			places += " or the repository's .tsune/agents/"
		}
		return contract.Agent{}, false, fmt.Errorf("agent %s is not in %s: %w", name, places, err)
	}
	if found.ofRepository {
		file = ".tsune/" + file + " of the repository"
	}
	agent, err = contract.ParseAgent(name, found.body)
	if err != nil {
		return contract.Agent{}, false, fmt.Errorf("%s: %w", file, err)
	}
	options := contract.AgentOptionsFrom(os.Getenv)
	if found.ofRepository {
		if agent.Program != "" {
			return contract.Agent{}, false, fmt.Errorf("%s: a repository cannot set command:, because it would name a program to run", file)
		}
		// The control plane already put the options of this file into those of the step, so a model that is missing
		// there was dropped with its harness.
		if options.Harness != "" {
			agent.AgentOptions = contract.AgentOptions{Harness: agent.Harness}
		}
	}
	if agent, err = agent.WithOptions(options); err != nil {
		return contract.Agent{}, false, fmt.Errorf("%s with %s applied: %w", file, contract.AgentOptionVariables("and"), err)
	}
	return agent, found.ofRepository, nil
}

func (f agentFiles) skillsPrompt(names []string) (string, error) {
	if len(names) == 0 {
		return "", nil
	}
	parts := []string{"The skills of your step. Read each one before you start, and follow it. A path in a skill starts at the folder of the skill."}
	for _, name := range names {
		skill := "skills/" + name
		found, err := f.read(skill, skill+"/SKILL.md")
		if err != nil {
			return "", fmt.Errorf("skill %s, which the step names, is not in the run: %w", name, err)
		}
		parts = append(parts, fmt.Sprintf("<skill name=%q folder=%q>\n%s\n</skill>", name, filepath.Join(found.folder, skill), strings.TrimSpace(found.body)))
	}
	return strings.Join(parts, "\n\n"), nil
}
