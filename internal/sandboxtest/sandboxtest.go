// Package sandboxtest is for the tests that need the real sandbox of this machine.
package sandboxtest

import (
	"os"
	"testing"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

// Env makes Need fail when its value is Required, so that no job of CI passes without these tests.
const (
	Env      = "TSUNE_TEST_SANDBOX"
	Required = "required"
)

// Need skips the test on a machine that cannot run the sandbox.
func Need(t *testing.T) {
	t.Helper()
	_, err := sandbox.New(sandbox.Options{Home: t.TempDir()})
	switch {
	case err == nil:
	case os.Getenv(Env) == Required:
		t.Fatalf("no sandbox here, and %s=%s: %v", Env, Required, err)
	default:
		t.Skipf("no sandbox here: %v", err)
	}
}
