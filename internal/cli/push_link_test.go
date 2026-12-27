package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestALinkInThePlaceOfAProtectedFolderHoldsThePushUntilAPersonAllowsIt(t *testing.T) {
	const place = "protected path .claude"
	control, remote := pushStep(t)
	shell(t, `mkdir -p tools/claude; echo '{}' > tools/claude/settings.json; ln -s tools/claude .claude; git add .; git commit -qm Tools`)
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if said := lastLine(stderr); !strings.Contains(said, "Push held: ") || !strings.Contains(said, place) {
		t.Errorf("the last line is %q, want a held push that names %s", said, place)
	}
	var held runnerv1.PushHeld
	if body, err := os.ReadFile(filepath.Join(control, contract.PushHeldFile)); err != nil {
		t.Error(err)
	} else if err := json.Unmarshal(body, &held); err != nil || len(held.Findings) != 1 || !strings.Contains(held.Findings[0], place) {
		t.Errorf("push-held.json = %s, err = %v, want one finding that names %s", body, err, place)
	}
	if patch := savedChange(t, control); !strings.Contains(patch, "b/.claude") {
		t.Errorf("the work is not saved as a patch: %q", patch)
	}
	t.Setenv(contract.PushAllowedByEnv, "ana")
	if code, stdout, stderr = push(t); code != 0 || !strings.Contains(stdout, place) || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want the allowed push", code, stdout, stderr)
	}
}
