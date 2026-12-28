//go:build darwin || linux

package sandbox

import (
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
)

func TestMain(m *testing.M) {
	BecomeStep(os.Args)
	os.Exit(m.Run())
}

func commandIn(t *testing.T, policy Policy, environment []string, program ...string) *exec.Cmd {
	t.Helper()
	args, files, cleanup, err := policy.Wrap(program, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	command := exec.Command(args[0], args[1:]...)
	command.Env, command.ExtraFiles = environment, files
	return command
}

func TestASandboxedCommandGetsTheFilesOfItsCaller(t *testing.T) {
	if _, err := New(Options{Home: t.TempDir()}); err != nil {
		t.Skipf("no sandbox here: %v", err)
	}
	proxy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	sandbox, err := New(Options{Home: t.TempDir(), Network: Network{Proxy: uint16(proxy.Addr().(*net.TCPAddr).Port)}})
	if err != nil {
		t.Fatal(err)
	}
	policy, environment, err := sandbox.Prepare(t.TempDir(), nil, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	for name, wrap := range map[string]func([]string, []*os.File) ([]string, []*os.File, func(), error){
		"Wrap": policy.Wrap,
		"WrapStep": func(command []string, files []*os.File) ([]string, []*os.File, func(), error) {
			return policy.WrapStep(t.Context(), command, files)
		},
	} {
		t.Run(name, func(t *testing.T) {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			args, files, cleanup, err := wrap([]string{"/bin/sh", "-c", "printf handed >&3"}, []*os.File{writer})
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command(args[0], args[1:]...)
			command.Env, command.ExtraFiles = environment, files
			output, err := command.CombinedOutput()
			cleanup()
			_ = writer.Close()
			if err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			if body, err := io.ReadAll(reader); err != nil || string(body) != "handed" {
				t.Fatalf("the command wrote %q to file 3: %v", body, err)
			}
		})
	}
}
