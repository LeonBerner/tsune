package harness

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

const kib = 1 << 10

// startedWith is the bytes of the prompt that a harness got, or -1 if it did not start.
func startedWith(t *testing.T, name string, system, task int) (int, error) {
	t.Helper()
	seen := filepath.Join(t.TempDir(), "seen")
	program := filepath.Join(t.TempDir(), name)
	script := fmt.Sprintf("#!/bin/sh\nfor each in \"$@\"; do printf '%%s' \"$each\"; done | tr -cd sT | wc -c > %[1]q\ntr -cd sT | wc -c >> %[1]q\n", seen)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	agent := Agent{Agent: contract.Agent{Name: "build", AgentOptions: contract.AgentOptions{Harness: name}, Program: program}}
	_, runErr := agent.Run(t.Context(), strings.Repeat("s", system), strings.Repeat("T", task), 0, io.Discard, io.Discard, "", noACP)
	body, err := os.ReadFile(seen)
	if err != nil {
		return -1, runErr
	}
	total := 0
	for _, line := range strings.Fields(string(body)) {
		count, err := strconv.Atoi(line)
		if err != nil {
			t.Fatal(err)
		}
		total += count
	}
	return total, runErr
}

// The flags of a harness have a few of the letters that startedWith counts.
const flagLetters = 400

var numbers = regexp.MustCompile(`\d[\d.,]*`)

func clearAboutLength(err error) bool {
	if err == nil || strings.Contains(err.Error(), "argument list too long") {
		return false
	}
	named := numbers.FindAllString(err.Error(), -1)
	slices.Sort(named)
	return len(slices.Compact(named)) >= 2
}

func TestAPromptThatTheSystemCannotGiveToAHarnessIsAClearError(t *testing.T) {
	type length struct{ system, task int }
	linux := runtime.GOOS == "linux"
	for _, test := range []struct {
		harness string
		length
		starts bool
	}{
		{"claude", length{100 * kib, 100 * kib}, true},
		{"pi", length{100 * kib, 100 * kib}, true},
		{"codex", length{100 * kib, 100 * kib}, true},
		{"agy", length{50 * kib, 50 * kib}, true},
		{"agy", length{100 * kib, 100 * kib}, !linux},
		{"claude", length{200 * kib, 1}, !linux},
		{"pi", length{200 * kib, 1}, !linux},
		{"pi", length{1, 200 * kib}, !linux},
		{"claude", length{3000 * kib, 1}, false},
		{"pi", length{1, 3000 * kib}, false},
		{"agy", length{1, 3000 * kib}, false},
		{"codex", length{3000 * kib, 3000 * kib}, true},
		{"claude", length{1, 3000 * kib}, true},
	} {
		got, err := startedWith(t, test.harness, test.system, test.task)
		sent := test.system + test.task
		switch {
		case test.starts && (err != nil || got < sent || got > sent+flagLetters):
			t.Errorf("%s with %d and %d bytes got %d bytes, err = %v, want it to start with all of them", test.harness, test.system, test.task, got, err)
		case !test.starts && (got >= 0 || !clearAboutLength(err)):
			t.Errorf("%s with %d and %d bytes got %d bytes, err = %v, want an error that names the size and the limit", test.harness, test.system, test.task, got, err)
		}
	}
}

func TestAPromptNearTheLimitStartsWholeOrIsAClearError(t *testing.T) {
	sizes := []int{128*kib - 1, 128 * kib, 128*kib + 1}
	if runtime.GOOS == "darwin" {
		sizes = nil
		for size := 768 * kib; size <= 1024*kib; size += 8 * kib {
			sizes = append(sizes, size)
		}
	}
	started, refused := false, false
	for _, size := range sizes {
		got, err := startedWith(t, "claude", size, 0)
		switch {
		case err == nil && got >= size:
			started = true
			if refused {
				t.Errorf("%d bytes start, and fewer bytes do not", size)
			}
		case got < 0 && clearAboutLength(err):
			refused = true
		default:
			t.Errorf("%d bytes: got %d bytes, err = %v", size, got, err)
		}
	}
	if !started || !refused {
		t.Errorf("some size starts: %t, some size is refused: %t, want both between %d and %d bytes", started, refused, sizes[0], sizes[len(sizes)-1])
	}
}

func TestAnAgentThatGetsItsPromptOverACPHasNoLimitOfAnArgument(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "received.json")
	t.Setenv(fakeACP, "end_turn")
	t.Setenv(fakeACPLog, logPath)
	system := strings.Repeat("s", 3000*kib)
	agent := Agent{Agent: contract.Agent{Name: "build", AgentOptions: contract.AgentOptions{Harness: "claude"}}}
	if _, err := agent.Run(t.Context(), system, "Fix it.", 0, io.Discard, io.Discard, "", func(string) (string, error) { return self, nil }); err != nil {
		t.Fatalf("err = %.300v", err)
	}
	var got received
	if data, err := os.ReadFile(logPath); err != nil || json.Unmarshal(data, &got) != nil || got.System != system {
		t.Fatalf("the agent got %d bytes, err = %v, want %d", len(got.System), err, len(system))
	}
}
