package harness

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"syscall"
)

// promptTooLong explains why the system did not start command. Claude Code gets its instructions in an argument, and
// Pi and agy also the task. Codex and an agent that speaks ACP get both on stdin.
func promptTooLong(command, env []string) error {
	longest, total := 0, 0
	for _, argument := range command {
		longest = max(longest, len(argument))
	}
	for _, text := range slices.Concat(command, env) {
		total += len(text) + 1
	}
	if most := 32*os.Getpagesize() - 1; runtime.GOOS == "linux" && longest > most {
		return fmt.Errorf("the prompt is too long for this system: it has %d bytes, and one argument of a program can have at most %d. Shorten the skills, the rules, the agent file or the request", longest, most)
	}
	return fmt.Errorf("the prompt is too long for this system: the arguments and the variables of the program have %d bytes, and they can have about %d together. Shorten the skills, the rules, the agent file or the request", total, mostArguments())
}

// mostArguments is ARG_MAX of macOS, and on Linux what execve(2) says.
func mostArguments() uint64 {
	const darwin, linux = 1 << 20, 6 << 20
	var stack syscall.Rlimit
	if runtime.GOOS == "darwin" || syscall.Getrlimit(syscall.RLIMIT_STACK, &stack) != nil {
		return darwin
	}
	return min(stack.Cur/4, linux)
}
