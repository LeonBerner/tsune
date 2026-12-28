//go:build darwin || linux

package sandbox

import (
	"io"
	"os"
	"os/exec"
	"testing"
)

func commandIn(t *testing.T, policy Policy, environment []string, program ...string) *exec.Cmd {
	t.Helper()
	return commandWith(t, policy, environment, nil, program...)
}

func commandWith(t *testing.T, policy Policy, environment []string, files []*os.File, program ...string) *exec.Cmd {
	t.Helper()
	args, inherited, cleanup, err := policy.Wrap(program, files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	command := exec.Command(args[0], args[1:]...)
	command.Env, command.ExtraFiles = environment, inherited
	return command
}

func TestASandboxedCommandGetsTheFilesOfItsCaller(t *testing.T) {
	sandbox, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Skipf("no sandbox here: %v", err)
	}
	policy, environment, err := sandbox.Prepare(t.TempDir(), nil, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	output, err := commandWith(t, policy, environment, []*os.File{writer}, "/bin/sh", "-c", "printf handed >&3").CombinedOutput()
	_ = writer.Close()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if body, err := io.ReadAll(reader); err != nil || string(body) != "handed" {
		t.Fatalf("the command wrote %q to file 3: %v", body, err)
	}
}
