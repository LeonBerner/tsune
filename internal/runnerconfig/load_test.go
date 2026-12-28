package runnerconfig

import (
	"os"
	"path/filepath"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func TestAPathInTheFileStartsAtItsFolder(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "runner.yaml"), []byte("control_plane: http://10.0.0.5:7331\ndata_directory: data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(directory))
	settings, err := Load(filepath.Join(filepath.Base(directory), "runner.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(here, filepath.Base(directory))
	if settings.DataDirectory != filepath.Join(folder, "data") || settings.TokenFile != filepath.Join(folder, "state", "runner.token") {
		t.Errorf("data_directory %q and token_file %q, want them in %s", settings.DataDirectory, settings.TokenFile, folder)
	}
}

func TestTheStepsOfALocalRunnerAreInTheSandboxUntilTheFileTurnsItOff(t *testing.T) {
	const noFile = "no file"
	for name, test := range map[string]struct {
		body      string
		isolation runnerv1.Isolation
	}{
		"no file":                          {noFile, runnerv1.IsolationProcess},
		"no word":                          {"slots: 2\n", runnerv1.IsolationProcess},
		"an empty block":                   {"sandbox:\n", runnerv1.IsolationProcess},
		"another setting of the sandbox":   {"sandbox:\n  read: [tools]\n", runnerv1.IsolationProcess},
		"on":                               {"sandbox:\n  enabled: true\n", runnerv1.IsolationProcess},
		"off":                              {"sandbox:\n  enabled: false\n", runnerv1.IsolationNone},
		"a Docker runner with no word":     {"docker:\n  image: runner:latest\n", runnerv1.IsolationContainer},
		"a Kubernetes runner with no word": {"kubernetes:\n  secret: agents\n", runnerv1.IsolationGVisor},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runner.yaml")
			if test.body != noFile {
				if err := os.WriteFile(path, []byte(test.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			settings, err := LoadOptional(path)
			if err != nil || settings.Isolation() != test.isolation {
				t.Errorf("isolation %s, err = %v; want %s", settings.Isolation(), err, test.isolation)
			}
		})
	}
}
