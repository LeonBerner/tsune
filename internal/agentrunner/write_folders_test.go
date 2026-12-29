package agentrunner

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

func TestTheRunnerMakesOnlyAMissingFolderWhoseParentExists(t *testing.T) {
	for _, onlyCheck := range []bool{false, true} {
		top, _, err := sandbox.Follow(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		at := func(name string) string { return filepath.Join(top, name) }
		for _, file := range []string{"there/file", "settings"} {
			if err := os.MkdirAll(filepath.Dir(at(file)), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at(file), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var log bytes.Buffer
		open := openWriteFolders([]string{at("new/inner"), at("new"), at("there"), at("settings"), at("no/parent"), at("settings/below")}, onlyCheck, &log)

		want := []string{at("new"), at("new/inner"), at("settings"), at("there")}
		if onlyCheck {
			want = []string{at("settings"), at("there")}
		}
		if !slices.Equal(open, want) {
			t.Errorf("only a check %t: open = %q, want %q", onlyCheck, open, want)
		}
		if _, err := os.Lstat(at("new/inner")); (err == nil) == onlyCheck {
			t.Errorf("only a check %t: the missing folder: %v", onlyCheck, err)
		}
		if _, err := os.Lstat(at("no")); err == nil {
			t.Errorf("the runner made %s", at("no"))
		}
		for _, path := range []string{"new", "new/inner", "no/parent", "settings/below"} {
			line := slices.IndexFunc(strings.Split(log.String(), "\n"), func(line string) bool {
				return strings.Contains(line, "sandbox.write") && strings.Contains(line, " "+at(path)+" ") || strings.Contains(line, " "+at(path)+",") || strings.Contains(line, " "+at(path)+":")
			})
			if line < 0 {
				t.Errorf("only a check %t: nothing says what became of %s:\n%s", onlyCheck, at(path), log.String())
			}
		}
	}
}
