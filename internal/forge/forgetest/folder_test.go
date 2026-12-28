package forgetest

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
)

func TestFolderContract(t *testing.T) {
	FolderContract(t, func(t *testing.T) FolderHost { return &memoryHost{t: t, forge: New()} })
}

type memoryHost struct {
	t     *testing.T
	forge *Forge
}

func (h *memoryHost) Forge() forge.Forge  { return h.forge }
func (h *memoryHost) Repo() forge.RepoRef { return ref("owner/repo") }

func (h *memoryHost) SetRemote(path string) {
	for line := range strings.SplitSeq(Git(h.t, path, "for-each-ref", "--format=%(refname:short)", "refs/heads"), "\n") {
		h.forge.SetBranch("owner/repo", line, Git(h.t, path, "rev-parse", "refs/heads/"+line))
	}
	blobs := map[string]string{}
	for commit := range strings.SplitSeq(Git(h.t, path, "rev-list", "--all"), "\n") {
		files, modes := map[string]string{}, map[string]string{}
		for entry := range strings.SplitSeq(strings.Trim(Git(h.t, path, "ls-tree", "-r", "-z", commit), "\x00"), "\x00") {
			about, file, _ := strings.Cut(entry, "\t")
			fields := strings.Fields(about)
			if fields[0] == ModeLink || fields[0] == ModeSubmodule {
				files[file], modes[file] = "", fields[0]
				continue
			}
			if _, read := blobs[fields[2]]; !read {
				blobs[fields[2]] = output(h.t, path, "cat-file", "blob", fields[2])
			}
			files[file] = blobs[fields[2]]
		}
		h.forge.SetCommit("owner/repo", commit, files)
		for file, mode := range modes {
			h.forge.SetMode("owner/repo", commit, file, mode)
		}
	}
}

// output keeps the white space that Git trims.
func output(t *testing.T, directory string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = directory
	content, err := command.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(content)
}

func (h *memoryHost) FailLookups() {
	h.forge.FolderFunc = func(context.Context, forge.RepoRef, string, string) (string, map[string][]byte, error) {
		return "", nil, forge.Classify(forge.Transient, errors.New("bad gateway"))
	}
}
