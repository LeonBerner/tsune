package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTsuneFindsOnlyProgramsThatNoStepCanChange(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(top, name) }
	for _, folder := range []string{"steps/bin", "system"} {
		if err := os.MkdirAll(at(folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, program := range []string{"steps/bin/both", "system/both", "steps/bin/only", "steps/linked"} {
		if err := os.WriteFile(at(program), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"system/linked": "steps/linked", "named": "steps/bin"} {
		if err := os.Symlink(at(target), at(name)); err != nil {
			t.Fatal(err)
		}
	}
	path := strings.Join([]string{"", ".", at("steps/bin"), at("named"), at("system")}, string(os.PathListSeparator))
	programs := NewPrograms(path, NewChangeable([]string{at("steps")}))

	if got := programs.Path(); got != at("system") {
		t.Errorf("Path = %q, want only %q", got, at("system"))
	}
	if got, want := programs.LeftOut(), []string{at("steps/bin"), at("named")}; !slices.Equal(got, want) {
		t.Errorf("LeftOut = %q, want %q", got, want)
	}
	if got, err := programs.Find("both"); err != nil || got != at("system/both") {
		t.Errorf("Find(both) = %q, %v", got, err)
	}
	for _, name := range []string{"only", "linked"} {
		var changeable *ChangeableError
		if _, err := programs.Find(name); !errors.As(err, &changeable) || changeable.Folder != at("steps") {
			t.Errorf("Find(%s) = %v, want an error that names %s", name, err, at("steps"))
		}
	}
	if _, err := programs.Find("nowhere"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("Find(nowhere) = %v", err)
	}
}
