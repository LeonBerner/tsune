package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/forgeauth"
	"github.com/LeonBerner/tsune/internal/harness"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/step/contract"
	"github.com/spf13/cobra"
)

func newAgentCommand(options *commandOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "agent <name>",
		Short: "Run one of the factory's agents inside a step",
		Long: "Run the agent in $TSUNE_DIR/agents/<name>.md on the job's prompt.\n\n" +
			"The agent's system prompt holds these parts, in this order:\n" +
			"  - where the agent works\n" +
			"  - when the project has a home repository: where its clone is, to read its AGENTS.md first, and the paths of its docs\n" +
			"  - in a home repository: the projects the agent may read, with the path of each that tsune checkout --read cloned\n" +
			"  - prompts/rules.md, if there is one\n" +
			"  - the text of the SKILL.md of each skill that the step names in " + contract.SkillsEnv + ", with the path of its folder\n" +
			"  - each skill in the home repository, with its description and the path of its SKILL.md\n" +
			"  - the agent file's prompt\n" +
			"A skill that the step names wins over the home's skill of the same name. The command leaves out a broken skill in the home, with a warning.\n\n" +
			contract.AgentOptionVariables("and") + ", when set, override the " + contract.AgentOptionNames("and") + " from the agent file. " +
			"A Claude Code agent runs through claude-agent-acp, its Agent Client Protocol adapter, when that is on PATH and the agent file sets no command.\n\n" +
			"Progress prints as readable lines. The command records the tokens and cost that the agent reports. " +
			"When the harness reports no cost, TSUNE_PRICES prices the tokens. " +
			"The command also records an estimate of the agent's context, at four bytes a token. " +
			"The estimate counts the system prompt, and the CLAUDE.md and AGENTS.md of the workspace and the home repository.\n\n" +
			"If the step goes past TSUNE_BUDGET, the command stops the agent when its harness reports what it spent. " +
			"An agent does not start when a budget only in dollars could not hold it, because its harness reports no cost and TSUNE_PRICES has no price for its model.\n\n" +
			"The command exits with the agent's exit code. " +
			"It exits with 75 when the harness's usage limit stopped the agent, so the job waits for the limit to reset and resumes at this step.\n\n" +
			"When the step has " + forgeauth.AgentTokenEnv + ", the agent gets that token, which only reads, in place of the step's forge token. " +
			"So the forge refuses a push or a comment, no matter how the agent makes one.",
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			control := os.Getenv(contract.DirectoryEnv)
			if control == "" {
				return errors.New("tsune agent runs inside a step, where TSUNE_DIR is set")
			}
			system, task, agent, err := agentTurn(control, args[0], options.stderr)
			if err != nil {
				return err
			}
			if err := useAgentToken(); err != nil {
				return err
			}
			context := append([]string{"CLAUDE.md", "AGENTS.md"}, homeInstructions()...)
			code, err := agent.Run(command.Context(), system, task, contextTokens(system, context), options.stdout, options.stderr, filepath.Join(control, contract.UsageFile), exec.LookPath)
			if err != nil {
				return fmt.Errorf("agent %s: %w", agent.Name, err)
			}
			if code != 0 {
				return &runner.OutcomeError{State: fmt.Sprintf("agent %s exited with status %d", agent.Name, code), ExitCode: code}
			}
			return nil
		},
	}
}

// The agent that this process starts gets the token that only reads. A script that starts an agent
// keeps the token that writes, for tsune push and tsune pr open.
func useAgentToken() error {
	swapped := forgeauth.ForAgent(os.Environ())
	names := append(slices.Clone(forgeauth.TokenVariables), forgeauth.AgentTokenEnv)
	for _, name := range names {
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	for _, entry := range swapped {
		if name, value, _ := strings.Cut(entry, "="); slices.Contains(names, name) {
			if err := os.Setenv(name, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func agentTurn(control, name string, warn io.Writer) (system, task string, agent harness.Agent, err error) {
	body, err := os.ReadFile(filepath.Join(control, "agents", name+".md"))
	if err != nil {
		return "", "", harness.Agent{}, fmt.Errorf("agent %s is not in the factory's agents/: %w", name, err)
	}
	settings, err := contract.ParseAgent(name, string(body))
	if err != nil {
		return "", "", harness.Agent{}, fmt.Errorf("agents/%s.md: %w", name, err)
	}
	settings, err = settings.WithOptions(contract.AgentOptionsFrom(os.Getenv))
	if err != nil {
		return "", "", harness.Agent{}, fmt.Errorf("agents/%s.md with %s applied: %w", name, contract.AgentOptionVariables("and"), err)
	}
	agent.Agent = settings
	if agent.Prices, err = contract.ParsePrices(os.Getenv(contract.PricesEnv)); err != nil {
		return "", "", harness.Agent{}, err
	}
	if agent.Budget, err = contract.ParseBudget(os.Getenv(contract.BudgetEnv)); err != nil {
		return "", "", harness.Agent{}, err
	}
	header := fmt.Sprintf("You are working in a clone of %s on branch %s.",
		os.Getenv(contract.RepoEnv), os.Getenv(contract.BranchEnv))
	if baseBranch := os.Getenv(contract.BaseBranchEnv); baseBranch != "" {
		baseRef := os.Getenv(contract.BaseRefEnv)
		if baseRef == "" {
			baseRef = contract.BaseRef(baseBranch)
		}
		header += fmt.Sprintf("\nThe target base branch is %s (base ref: %s).", baseBranch, baseRef)
	}
	header += fmt.Sprintf("\nThe control directory is %s. Files named below without a path are there.", control)
	parts := []string{header}
	if home := homePrompt(); home != "" {
		parts = append(parts, home)
	}
	if projects := readReposPrompt(control); projects != "" {
		parts = append(parts, projects)
	}
	if siblings := siblingsPrompt(); siblings != "" {
		parts = append(parts, siblings)
	}
	if rules, err := os.ReadFile(filepath.Join(control, "prompts", "rules.md")); err == nil && strings.TrimSpace(string(rules)) != "" {
		parts = append(parts, strings.TrimSpace(string(rules)))
	}
	named := strings.Fields(os.Getenv(contract.SkillsEnv))
	skills, err := skillsPrompt(control, named)
	if err != nil {
		return "", "", harness.Agent{}, err
	}
	if skills != "" {
		parts = append(parts, skills)
	}
	if index := homeSkillsIndex(named, warn); index != "" {
		parts = append(parts, index)
	}
	parts = append(parts, agent.Prompt)
	prompt, err := os.ReadFile(filepath.Join(control, contract.PromptFile))
	if err != nil {
		return "", "", harness.Agent{}, fmt.Errorf("read the job's prompt: %w", err)
	}
	return strings.Join(parts, "\n\n"), string(prompt), agent, nil
}

// contextTokens estimates at four bytes a token.
func contextTokens(system string, files []string) int64 {
	size := int64(len(system))
	var counted []os.FileInfo
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || slices.ContainsFunc(counted, func(seen os.FileInfo) bool { return os.SameFile(seen, info) }) {
			continue
		}
		counted = append(counted, info)
		size += info.Size()
	}
	return size / 4
}

func skillsPrompt(control string, names []string) (string, error) {
	if len(names) == 0 {
		return "", nil
	}
	parts := []string{"The skills of your step. Read each one before you start, and follow it. A path in a skill starts at the folder of the skill."}
	for _, name := range names {
		folder := filepath.Join(control, "skills", name)
		body, err := os.ReadFile(filepath.Join(folder, "SKILL.md"))
		if err != nil {
			return "", fmt.Errorf("skill %s, which the step names, is not in the run: %w", name, err)
		}
		parts = append(parts, fmt.Sprintf("<skill name=%q folder=%q>\n%s\n</skill>", name, folder, strings.TrimSpace(string(body))))
	}
	return strings.Join(parts, "\n\n"), nil
}

// Codex, Pi and agy load no skills of their own, so every harness gets this list.
func homeSkillsIndex(named []string, warn io.Writer) string {
	skills := homeSkills(named, warn)
	if len(skills) == 0 {
		return ""
	}
	slices.SortStableFunc(skills, func(a, b listedSkill) int { return strings.Compare(a.Name, b.Name) })
	lines := []string{"Skills you can read. Open a SKILL.md when its description fits the task:"}
	for _, skill := range skills {
		lines = append(lines, fmt.Sprintf("- %s: %s (%s)", skill.Name, skill.Description, skill.Path))
	}
	return strings.Join(lines, "\n")
}
