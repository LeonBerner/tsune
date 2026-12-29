package runner

import (
	"cmp"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

const codexLoginTimeout = 30 * time.Second

// codex exec reads no OPENAI_API_KEY of its own, so a login is the only way a
// Codex step sends it. The key goes on stdin, never on the command line. The codex
// and what it starts, such as node, come from the runner's own PATH, so no factory
// file and no file of a step runs here.
func loginCodex(options WorkspaceOptions, environment []string) error {
	key := lastValue(environment, "OPENAI_API_KEY")
	if key == "" {
		return nil
	}
	programs := options.Programs
	if programs == nil {
		programs = sandbox.NewPrograms(cmp.Or(lastValue(options.Environment, "PATH"), defaultPath), sandbox.Changeable{})
	}
	program, err := programs.Find("codex")
	if err != nil {
		// The runner says at its start that it takes no codex that a step can change.
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), codexLoginTimeout)
	defer cancel()
	login := exec.CommandContext(ctx, program, "login", "--with-api-key")
	login.Env = append(slices.Clone(environment), "PATH="+programs.Path())
	login.Stdin = strings.NewReader(key)
	// Its output is not kept: it could echo the key.
	if err := login.Run(); err != nil {
		return fmt.Errorf("log Codex in with OPENAI_API_KEY: %s login --with-api-key: %w", program, err)
	}
	return nil
}

// When name is listed twice, a process sees the last value.
func lastValue(environment []string, name string) string {
	value := ""
	for _, entry := range environment {
		if found, ok := strings.CutPrefix(entry, name+"="); ok {
			value = found
		}
	}
	return value
}
