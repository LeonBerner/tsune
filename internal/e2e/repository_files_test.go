package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/runner"
)

func TestTheRunnerWritesEachFileThatAJobTakesFromItsRepository(t *testing.T) {
	const skill = "---\nname: house\ndescription: Ours.\n---\nOurs.\n"
	person, err := factory.FromSources(map[string]string{
		"agents/work.md":         "---\nharness: claude\n---\nMine.\n",
		"skills/house/SKILL.md":  strings.Replace(skill, "Ours.\n---\nOurs.", "Mine.\n---\nMine.", 1),
		"skills/house/mine.md":   "Mine.",
		"pipelines/default.yaml": "description: Build.\nwork: [build]\nsteps:\n  - {name: build, agent: work, skills: [house]}\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("d", 100)
	files := map[string]string{
		"agents/" + name + ".md":                        "---\nharness: claude\n---\nOurs.\n",
		"pipelines/default.yaml":                        "steps:\n  - {name: make, agent: " + name + ", skills: [house]}\n",
		"skills/house/SKILL.md":                         skill,
		"skills/house/data.bin":                         "\xff\x00",
		"skills/house/end.":                             "",
		"skills/house/X/a":                              "a",
		"skills/house/x/b":                              "b",
		"skills/house/" + strings.Repeat("a/", 7) + "a": "ten levels",
		"skills/house/" + strings.Repeat(name+"/", 4) + strings.Repeat("e", 512-13-404): "512 bytes",
	}
	job, err := person.WithRepositoryFiles("default", files)
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Files) != len(files)-1 {
		t.Fatalf("the run carries %d files, want each one but the pipeline", len(job.Files))
	}
	for what, carried := range map[string]map[string]string{"of the repository": job.Files, "of the person": person.FilesFor(job.Pipeline)} {
		t.Run("the files "+what, func(t *testing.T) {
			root := t.TempDir()
			workspace, err := runner.PrepareWorkspace(runner.WorkspaceOptions{Request: runnerv1.RunRequest{Files: carried}, Root: root, Home: filepath.Join(root, "home")})
			if err != nil {
				t.Fatal(err)
			}
			for file, want := range carried {
				if got, err := os.ReadFile(filepath.Join(workspace.Control, filepath.FromSlash(file))); err != nil || string(got) != want {
					t.Errorf("%s has %q, want %q: %v", file, got, want, err)
				}
			}
		})
	}
}
