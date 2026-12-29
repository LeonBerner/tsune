package cli

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
)

func TestAFolderOfACloneFollowsTheRulesOfAForge(t *testing.T) {
	forgetest.FolderContract(t, func(t *testing.T) forgetest.FolderHost { return &cloneHost{t: t} })
}

type otherCalls = forge.Forge

// cloneHost answers Folder from a new clone of the remote.
type cloneHost struct {
	otherCalls
	t      *testing.T
	remote string
	fails  bool
}

func (h *cloneHost) Forge() forge.Forge { return h }
func (h *cloneHost) Repo() forge.RepoRef {
	return forge.RepoRef{Host: "github.com", Owner: "owner", Name: "repo"}
}
func (h *cloneHost) SetRemote(path string) { h.remote = path }
func (h *cloneHost) FailLookups()          { h.fails = true }

func (h *cloneHost) Folder(ctx context.Context, _ forge.RepoRef, ref, path string) (string, map[string][]byte, error) {
	if h.fails {
		return "", nil, forge.Classify(forge.Transient, errors.New("bad gateway"))
	}
	clone := filepath.Join(h.t.TempDir(), "clone")
	forgetest.Git(h.t, h.t.TempDir(), "clone", "--quiet", h.remote, clone)
	if branch, full := strings.CutPrefix(ref, "refs/heads/"); full {
		ref = "refs/remotes/origin/" + branch
	}
	if err := exec.CommandContext(ctx, "git", "-C", clone, "checkout", "--quiet", "--detach", ref).Run(); err != nil {
		return "", nil, forge.Classify(forge.NotFound, err)
	}
	files, err := cloneFolder(ctx, clone, path)
	if err != nil {
		return "", nil, err
	}
	return forgetest.Git(h.t, clone, "rev-parse", "HEAD"), files, nil
}
