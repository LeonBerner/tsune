package gittest

import (
	"os"
	"strings"
	"testing"
)

func TestPlainGitStartsTheProgramOfEachSetting(t *testing.T) {
	for _, setting := range Settings {
		t.Run(setting.Name, func(t *testing.T) {
			t.Parallel()
			directory, _ := Repository(t)
			program, started := Program(t)
			setting.Plant(t, directory, program, started)
			output, _ := Shell(t, directory, setting.Control)
			if started() == "" {
				t.Errorf("git started nothing, so no test with this setting can fail:\n%s", output)
			}
		})
	}
}

func TestGitReachesNoForgeAfterOffline(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH"))
	folder, err := Offline()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	output, err := Shell(t, t.TempDir(), "git ls-remote https://forge.example.test/owner/repo.git")
	if err == nil || !strings.Contains(output, "127.0.0.1") {
		t.Errorf("err = %v, output = %s; want a refusal at 127.0.0.1", err, output)
	}
}
