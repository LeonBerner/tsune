package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func controlWith(t *testing.T, files map[string]string) string {
	t.Helper()
	control := t.TempDir()
	for path, body := range files {
		target := filepath.Join(control, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return control
}

func TestANameNeverLeadsOutOfTheFolderOfItsKind(t *testing.T) {
	control := controlWith(t, map[string]string{
		"agents/build.md":                   agentFile("claude", "The person builds."),
		"skills/tests/SKILL.md":             skillFile("tests", "The person tests."),
		"repository/agents/build.md":        agentFile("claude", "The repository builds."),
		"repository/skills/extra/SKILL.md":  skillFile("extra", "The repository adds."),
		"repository/skills/extra/agents.md": "",
	})
	for _, workStep := range []bool{false, true} {
		files := agentFiles{control: control, workStep: workStep}
		if _, _, err := files.agent("../repository/agents/build"); err == nil {
			t.Errorf("work step %t: an agent came from another folder", workStep)
		}
		if _, err := files.skillsPrompt([]string{"../repository/skills/extra"}); err == nil {
			t.Errorf("work step %t: a skill came from another folder", workStep)
		}
	}
}

func TestABrokenFileOfTheRepositoryIsNotReplacedByThatOfThePerson(t *testing.T) {
	control := controlWith(t, map[string]string{
		"agents/build.md":                 agentFile("claude", "The person builds."),
		"skills/tests/SKILL.md":           skillFile("tests", "The person tests."),
		"repository/skills/tests/tone.md": "No main file.\n",
		"repository/agents":               "A file, so nobody can look for an agent in it.\n",
	})
	files := agentFiles{control: control, workStep: true}
	if prompt, err := files.skillsPrompt([]string{"tests"}); err == nil || !strings.Contains(err.Error(), "skill tests") {
		t.Errorf("prompt = %q, err = %v, want an error that names the skill", prompt, err)
	}
	if agent, _, err := files.agent("build"); err == nil {
		t.Errorf("agent = %+v, want an error", agent)
	}
}
