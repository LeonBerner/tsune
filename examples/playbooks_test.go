package examples_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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

// archiveOfGitHub has the layout of an archive of GitHub: one folder with the name of the version, after a global header.
func archiveOfGitHub(t *testing.T) []byte {
	t.Helper()
	files := map[string]string{"README.md": "# Tsune\n", "agents/other.md": "Not of the template.\n"}
	for path, body := range templateFiles(t) {
		files["templates/playbooks/"+path] = body
	}
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	writer := tar.NewWriter(compressed)
	write := func(header *tar.Header, body string) {
		t.Helper()
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": strings.Repeat("0", 40)}}, "")
	for _, path := range slices.Sorted(maps.Keys(files)) {
		write(&tar.Header{Typeflag: tar.TypeReg, Name: "tsune-main/" + path, Mode: 0o644, Size: int64(len(files[path]))}, files[path])
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

const archiveAddress = "https://github.com/LeonBerner/tsune/archive/refs/heads/main.tar.gz"

func copyTemplateAsTheGuideSays(t *testing.T, home string, answer http.HandlerFunc) (output string, err error) {
	t.Helper()
	commands := blockAfter(t, readDoc(t, "agents-and-skills.md"), "## Use our way of working", "sh")
	if strings.Count(commands, archiveAddress) != 1 {
		t.Fatalf("the guide does not get %s once:\n%s", archiveAddress, commands)
	}
	server := httptest.NewServer(answer)
	defer server.Close()
	command := exec.CommandContext(t.Context(), "/bin/sh", "-c", strings.ReplaceAll(commands, archiveAddress, server.URL))
	command.Dir = t.TempDir()
	temporary := t.TempDir()
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + temporary}
	combined, err := command.CombinedOutput()
	if left := filesIn(t, temporary); len(left) != 0 {
		t.Errorf("the command leaves %d temporary files", len(left))
	}
	return string(combined), err
}

func gives(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }
}

func TestTheCommandOfTheGuideCopiesTheWholeTemplateAndKeepsEachFileThatIsThere(t *testing.T) {
	home, archive := t.TempDir(), gives(archiveOfGitHub(t))
	folder := filepath.Join(home, ".tsune")
	if output, err := copyTemplateAsTheGuideSays(t, home, archive); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	want := templateFiles(t)
	if got := filesIn(t, folder); !maps.Equal(got, want) {
		t.Fatalf("the folder has %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
	requireWholeTemplate(t, loadAsSetupCheck(t, folder, "default"))

	for path, body := range map[string]string{"agents/implement.md": "---\nharness: codex\n---\nOurs.\n", "agents/ours.md": "Ours.\n", "config.yaml": "# Ours.\n"} {
		writeFactoryFile(t, folder, path, body)
		want[path] = body
	}
	if err := os.Remove(filepath.Join(folder, "agents", "review.md")); err != nil {
		t.Fatal(err)
	}
	output, err := copyTemplateAsTheGuideSays(t, home, archive)
	if err != nil {
		t.Fatalf("a second copy: %v: %s", err, output)
	}
	if got := filesIn(t, folder); !maps.Equal(got, want) {
		t.Errorf("after a second copy, the folder has %v", got)
	}
	if !strings.Contains(output, "kept") || !strings.Contains(output, "agents/implement.md") {
		t.Errorf("a second copy does not say that it kept agents/implement.md:\n%s", output)
	}
}

func TestTheCommandOfTheGuideCopiesNothingWhenTheDownloadFails(t *testing.T) {
	archive := archiveOfGitHub(t)
	for name, answer := range map[string]http.HandlerFunc{
		"no such version": http.NotFound,
		"a download that breaks off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(archive)))
			_, _ = w.Write(archive[:len(archive)/2])
		},
		"an archive that is not whole": gives(archive[:len(archive)/2]),
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			output, err := copyTemplateAsTheGuideSays(t, home, answer)
			if err == nil || strings.TrimSpace(output) == "" {
				t.Errorf("err = %v, output = %q, want a failure with a message", err, output)
			}
			if got := filesIn(t, home); len(got) != 0 {
				t.Errorf("the command copied %v", slices.Sorted(maps.Keys(got)))
			}
		})
	}
}

func TestTheCommandOfTheGuideSaysWhereALinkLeads(t *testing.T) {
	home, elsewhere := t.TempDir(), t.TempDir()
	elsewhere, err := filepath.EvalSymlinks(elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, ".tsune")
	if err := os.MkdirAll(filepath.Join(folder, "scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"agents": elsewhere, "scripts/review.sh": filepath.Join(home, "gone")} {
		if err := os.Symlink(target, filepath.Join(folder, link)); err != nil {
			t.Fatal(err)
		}
	}
	output, err := copyTemplateAsTheGuideSays(t, home, gives(archiveOfGitHub(t)))
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if !strings.Contains(output, filepath.Join(elsewhere, "review.md")) {
		t.Errorf("the output does not name the folder that agents/ leads to:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "review.md")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Join(home, "gone")); err == nil {
		t.Error("the command wrote through a link to a file that does not exist")
	}
}
