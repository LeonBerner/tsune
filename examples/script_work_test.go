package examples

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAScriptLeavesTheBaseAndTheWorkToTsune(t *testing.T) {
	const (
		opens   = "push\nagent publish\npr open --title Title --body-file CONTROL/pr-body.md\n"
		changed = "The work needed no change.\n"
	)
	ofThePolicy := regexp.MustCompile(`(?m)^base -.*\n`)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		script, name string
		environment  []string
		files        map[string]string
		code         int
		calls        string
		git          string
		result       string
	}{
		{"check.sh", "checks that pass", nil, nil, 0, "check\n", "", ""},
		{"check.sh", "checks that fail", []string{"CHECK_STATUS=2"}, map[string]string{"checks.json": "{}"}, 2, "check\nagent fix-checks\ncheck\n", "diff --quiet HEAD\n", ""},
		{"check.sh", "checks that did not run", []string{"CHECK_STATUS=2"}, nil, 2, "check\n", "", ""},
		{"check.sh", "checks that wait", []string{"CHECK_STATUS=75"}, nil, 75, "check\n", "", ""},
		{"publish.sh", "a push", nil, nil, 0, opens, "", "Opened: https://forge.example.test/pr/1\n"},
		{"publish.sh", "no work", []string{"PUSH_STATUS=3"}, nil, 0, "push\n", "", changed},
		{"publish.sh", "no work and a result", []string{"PUSH_STATUS=3"}, map[string]string{"result.md": "It is there already.\n"}, 0, "push\n", "", "It is there already.\n"},
		{"publish.sh", "no work and an empty result", []string{"PUSH_STATUS=3"}, map[string]string{"result.md": ""}, 0, "push\n", "", changed},
		{"publish.sh", "a push that fails", []string{"PUSH_STATUS=1"}, nil, 1, "push\n", "", ""},
		{"publish.sh", "a push that is refused", []string{"PUSH_STATUS=2"}, nil, 2, "push\n", "", ""},
		{"publish.sh", "a push that waits", []string{"PUSH_STATUS=75"}, nil, 75, "push\n", "", ""},
		{"publish.sh", "an agent that fails", []string{"AGENT_STATUS=3"}, nil, 3, "push\nagent publish\n", "", ""},
		{"merge-gate.sh", "a judgment", nil, nil, 0, "base\nagent merge-gate\ngate --tripwire\n", "", ""},
		{"merge-gate.sh", "a tripwire that fails", []string{"GATE_STATUS=2"}, nil, 2, "base\nagent merge-gate\ngate --tripwire\n", "", ""},
		{"merge-gate.sh", "a judge that fails", []string{"AGENT_STATUS=3"}, nil, 3, "base\nagent merge-gate\n", "", ""},
		{"merge-gate.sh", "no work", []string{"BASE_STATUS=3"}, nil, 0, "base\n", "", ""},
		{"merge-gate.sh", "a base that fails", []string{"BASE_STATUS=1"}, nil, 1, "base\n", "", ""},
		{"merge-gate.sh", "a base that is refused", []string{"BASE_STATUS=2"}, nil, 2, "base\n", "", ""},
		{"merge-gate.sh", "an accepted review", []string{"VERDICT=accepted"}, map[string]string{"review.json": "{}"}, 0, "verdict\nbase\nagent merge-gate\ngate --tripwire\n", "", ""},
		{"merge-gate.sh", "a review that asks for changes", []string{"VERDICT=changes_requested"}, map[string]string{"review.json": "{}"}, 0, "verdict\n", "", ""},
	} {
		t.Run(test.script+"/"+test.name, func(t *testing.T) {
			origin, work := scriptRepository(t)
			control, programs, notes := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "git")
			for name, body := range test.files {
				if err := os.WriteFile(filepath.Join(control, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			wrapper := "#!/bin/sh\necho \"$*\" >> '" + notes + "'\nexec '" + git + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(programs, "git"), []byte(wrapper), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
			environment := append([]string{"TSUNE_DIR=" + control, "TSUNE_BRANCH=tsune/j_1", "TSUNE_BASE_REF=refs/remotes/origin/none", "TSUNE_BASE_SHA=", "TSUNE_BASE_BRANCH=main"}, test.environment...)
			calls, code := scriptStatus(t, test.script, work, origin, environment...)
			if calls = ofThePolicy.ReplaceAllString(strings.ReplaceAll(calls, control, "CONTROL"), ""); code != test.code || calls != test.calls {
				t.Errorf("code = %d, tsune got %q, want %d and %q", code, calls, test.code, test.calls)
			}
			if asked, err := os.ReadFile(notes); string(asked) != test.git || err != nil && !os.IsNotExist(err) {
				t.Errorf("git got %q, err = %v, want %q", asked, err, test.git)
			}
			if result, err := os.ReadFile(filepath.Join(control, "result.md")); string(result) != test.result || err != nil && !os.IsNotExist(err) {
				t.Errorf("result.md = %q, err = %v, want %q", result, err, test.result)
			}
		})
	}
}

func TestOnlyTheCheckoutScriptReadsTheBaseOfItsEnvironment(t *testing.T) {
	base := regexp.MustCompile(`\$\{?TSUNE_BASE|refs/remotes|rev-list|merge-base|--base`)
	files, err := filepath.Glob(filepath.Join("factory", "scripts", "*.sh"))
	if err != nil || len(files) == 0 {
		t.Fatalf("files = %v, err = %v", files, err)
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if found := base.FindString(string(body)); found != "" && filepath.Base(file) != "checkout.sh" {
			t.Errorf("%s has %s", file, found)
		}
	}
}
