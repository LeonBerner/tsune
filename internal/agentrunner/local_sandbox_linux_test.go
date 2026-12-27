package agentrunner

import (
	"io"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

var sandboxDenial = regexp.MustCompile(`No such file or directory|Directory nonexistent|Read-only file system`)

var networkDenial = regexp.MustCompile(`network is unreachable`)

func requireSandbox(t *testing.T) {
	t.Helper()
	if output, err := exec.Command("bwrap", "--unshare-all", "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "true").CombinedOutput(); err != nil {
		t.Skipf("bubblewrap cannot sandbox steps here: %v: %s", err, output)
	}
}

func TestSandboxRefusesToStartWithoutBubblewrap(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := NewLocal(Settings{DataDirectory: t.TempDir(), Sandbox: Sandbox{Enabled: true}}, io.Discard)
	if err == nil {
		t.Fatal("the runner started without bwrap")
	}
	for _, want := range []string{"bwrap is not on PATH", "bubblewrap package", "sandbox.enabled: false"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("message %q lacks %q", err, want)
		}
	}
}
