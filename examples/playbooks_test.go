package examples_test

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func requireWholeTemplate(t *testing.T, loaded *factory.Factory) {
	t.Helper()
	replaces := []string{"agents/implement.md", "agents/publish.md", "pipelines/default.yaml"}
	var adds []string
	for _, file := range slices.Sorted(maps.Keys(templateFiles(t))) {
		if !slices.Contains(replaces, file) && file != "skills/README.md" {
			adds = append(adds, file)
		}
	}
	if !slices.Equal(loaded.Folder.Replaces, replaces) || !slices.Equal(loaded.Folder.Adds, adds) {
		t.Errorf("the template replaces %v and adds %v\nwant it to replace %v and to add %v", loaded.Folder.Replaces, loaded.Folder.Adds, replaces, adds)
	}
	requireCoreForTheAgentsThatFollowIt(t, loaded)
	for _, script := range []string{"review.sh", "revise.sh"} {
		if agents := loaded.StepAgents(runnerv1.Step{Name: "ours", Run: script}); len(agents) == 0 {
			t.Errorf("%s of the template starts no agent of it", script)
		}
	}
	for _, file := range []string{"first-review.json", contract.ReviewHistoryFile} {
		if !strings.Contains(loaded.Agents["review"].Prompt, file) {
			t.Errorf("agents/review.md never tells the reviewer about %s", file)
		}
	}
}

func TestAPipelineThatNamesAnAgentOfTheTemplateNeedsTheTemplate(t *testing.T) {
	const pipeline = "description: Ours.\nsteps:\n  - name: look\n    agent: review\n"
	directory := t.TempDir()
	writeFactoryFile(t, directory, "pipelines/ours.yaml", pipeline)
	if _, err := factory.Load(directory); err == nil || !strings.Contains(err.Error(), `pipelines/ours.yaml: step look: agent "review" is not in agents/`) {
		t.Errorf("err = %v, want it to name the missing agent", err)
	}
	if err := os.CopyFS(directory, os.DirFS(filepath.Join(repoRoot(t), "templates", "playbooks"))); err != nil {
		t.Fatal(err)
	}
	if _, err := factory.Load(directory); err != nil {
		t.Errorf("with the template: %v", err)
	}
}

func filesIn(t *testing.T, directory string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		relative, _ := filepath.Rel(directory, path)
		files[filepath.ToSlash(relative)] = string(body)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func templateFiles(t *testing.T) map[string]string {
	t.Helper()
	return filesIn(t, filepath.Join(repoRoot(t), "templates", "playbooks"))
}

const repositoryAddress = "https://github.com/LeonBerner/tsune"

func repositoryOfTheTemplate(t *testing.T) string {
	t.Helper()
	repository := t.TempDir()
	for _, folder := range []string{"templates", "examples/pipelines"} {
		if err := os.CopyFS(filepath.Join(repository, folder), os.DirFS(filepath.Join(repoRoot(t), folder))); err != nil {
			t.Fatal(err)
		}
	}
	for _, arguments := range [][]string{
		{"init", "--quiet", "--initial-branch=main"},
		{"add", "--all"},
		{"-c", "user.name=tester", "-c", "user.email=tester@example.test", "commit", "--quiet", "--message=Template"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = repository
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", arguments, err, output)
		}
	}
	return repository
}

func runCommandsOfAGuide(t *testing.T, commands, directory, home, repository string) string {
	t.Helper()
	if strings.Count(commands, repositoryAddress) != 1 {
		t.Fatalf("the guide does not clone %s once:\n%s", repositoryAddress, commands)
	}
	commands = strings.ReplaceAll(commands, repositoryAddress, "file://"+repository)
	command := exec.CommandContext(t.Context(), "/bin/sh", "-c", commands+"\nif [ -e \"$new\" ]; then echo \"$new stays\"; exit 1; fi")
	command.Dir = directory
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	return string(output)
}

func copyTemplateAsTheGuideSays(t *testing.T, home, repository string) string {
	t.Helper()
	return runCommandsOfAGuide(t, blockAfter(t, readDoc(t, "agents-and-skills.md"), "## Use our way of working", "sh"), t.TempDir(), home, repository)
}

func TestTheCommandOfTheGuideCopiesTheWholeTemplateAndKeepsEachFileThatIsThere(t *testing.T) {
	repository := repositoryOfTheTemplate(t)
	for name, isSetUp := range map[string]bool{"with a folder of Tsune": true, "with no folder of Tsune": false} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			folder := filepath.Join(home, ".tsune")
			if isSetUp {
				if err := os.Mkdir(folder, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			output := copyTemplateAsTheGuideSays(t, home, repository)
			want := templateFiles(t)
			if got := filesIn(t, folder); !maps.Equal(got, want) {
				t.Fatalf("the folder has %v, want %v\n%s", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)), output)
			}
			requireWholeTemplate(t, loadAsSetupCheck(t, folder, "default"))

			for path, body := range map[string]string{"agents/implement.md": "---\nharness: codex\n---\nOurs.\n", "agents/ours.md": "Ours.\n", "config.yaml": "# Ours.\n"} {
				writeFactoryFile(t, folder, path, body)
				want[path] = body
			}
			if err := os.Remove(filepath.Join(folder, "agents", "review.md")); err != nil {
				t.Fatal(err)
			}
			output = copyTemplateAsTheGuideSays(t, home, repository)
			if got := filesIn(t, folder); !maps.Equal(got, want) {
				t.Errorf("after a second copy, the folder has %v", slices.Sorted(maps.Keys(got)))
			}
			if !copied(output, "agents/review.md") || copied(output, "agents/implement.md") {
				t.Errorf("a second copy does not show that it copied only agents/review.md:\n%s", output)
			}
		})
	}
}

func copied(output, file string) bool {
	return slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
		return strings.Contains(line, "->") && strings.Contains(line, file)
	})
}

func TestTheCommandOfTheGuideCopiesNothingWhenTheCloneFails(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".tsune"), 0o700); err != nil {
		t.Fatal(err)
	}
	if output := copyTemplateAsTheGuideSays(t, home, filepath.Join(home, "gone")); !strings.Contains(output, "fatal:") {
		t.Errorf("the output does not say that the clone failed:\n%s", output)
	}
	if got := filesIn(t, home); len(got) != 0 {
		t.Errorf("the command copied %v", slices.Sorted(maps.Keys(got)))
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestTheCommandsOfTheGuidesWriteNothingThroughALink(t *testing.T) {
	repository := repositoryOfTheTemplate(t)
	for name, install := range map[string]func(t *testing.T, home string) string{
		"the template": func(t *testing.T, home string) string { return copyTemplateAsTheGuideSays(t, home, repository) },
		"the recipe": func(t *testing.T, home string) string {
			commands := blockAfter(t, readDoc(t, "recipes.md"), "## Cross-model review", "sh")
			return runCommandsOfAGuide(t, commands, filepath.Join(home, ".tsune"), home, repository)
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			folder := filepath.Join(home, ".tsune")
			writeFactoryFile(t, home, "file", "Ours.\n")
			link(t, filepath.Join(home, "file"), filepath.Join(folder, "scripts", "revise.sh"))
			link(t, filepath.Join(home, "gone"), filepath.Join(folder, "scripts", "review.sh"))
			output := install(t, home)
			if body, err := os.ReadFile(filepath.Join(home, "file")); err != nil || string(body) != "Ours.\n" {
				t.Errorf("the linked file has %q, err = %v, want it unchanged:\n%s", body, err, output)
			}
			if _, err := os.Stat(filepath.Join(folder, "skills", "core", "SKILL.md")); err != nil {
				t.Errorf("the command did not copy the rest: %v\n%s", err, output)
			}
			if _, err := os.Lstat(filepath.Join(home, "gone")); err == nil {
				t.Errorf("the command wrote through a link that leads nowhere:\n%s", output)
			}
		})
	}
}

func TestTheCommandOfTheGuideSaysThatItCopiesNothingIntoALinkedFolder(t *testing.T) {
	home, elsewhere := t.TempDir(), t.TempDir()
	folder := filepath.Join(home, ".tsune")
	link(t, elsewhere, filepath.Join(folder, "agents"))
	output := copyTemplateAsTheGuideSays(t, home, repositoryOfTheTemplate(t))
	if got := filesIn(t, elsewhere); len(got) != 0 {
		t.Errorf("the command copied %v into the linked folder", slices.Sorted(maps.Keys(got)))
	}
	if !slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
		return strings.HasPrefix(line, "cp: ") && strings.Contains(line, "agents")
	}) {
		t.Errorf("the output has no error for agents/:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(folder, "pipelines", "default.yaml")); err != nil {
		t.Errorf("the command did not copy the rest: %v\n%s", err, output)
	}
}
