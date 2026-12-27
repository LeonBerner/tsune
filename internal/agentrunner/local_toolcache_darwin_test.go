package agentrunner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
)

func TestEachStepOfARunGetsAToolCacheOfItsOwn(t *testing.T) {
	s := newSandboxedRunner(t, Sandbox{}, "")
	report := func(name string) string { return filepath.Join(s.output, name) }
	script := func(name string) string {
		return `test -n "$xcrun_db"
if test -e "$xcrun_db"; then state=present; else state=absent; fi
echo "$state $xcrun_db" > ` + quote(report(name)) + `
echo "written by ` + name + `" > "$xcrun_db"`
	}
	request := sandboxedRequest("")
	request.Steps = []runnerv1.Step{{Name: "first", Run: script("first")}, {Name: "second", Run: script("second")}}
	if result := s.local.Execute(t.Context(), request); result.State != runner.StateSucceeded {
		t.Fatalf("result = %+v", result)
	}
	paths := map[string]string{}
	for _, name := range []string{"first", "second"} {
		body, err := os.ReadFile(report(name))
		if err != nil {
			t.Fatal(err)
		}
		state, path, _ := strings.Cut(strings.TrimSpace(string(body)), " ")
		if state != "absent" {
			t.Errorf("the tool cache of the %s step was %s before the step started: %s", name, state, path)
		}
		paths[name] = path
	}
	if paths["first"] == paths["second"] {
		t.Errorf("both steps have the tool cache %s", paths["first"])
	}
}
