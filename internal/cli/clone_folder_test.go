package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	disk, err := openClone(ctx, clone, ".")
	if err != nil {
		return "", nil, err
	}
	defer disk.close()
	files, err := disk.folder(ctx, path)
	if err != nil {
		return "", nil, err
	}
	return forgetest.Git(h.t, clone, "rev-parse", "HEAD"), files, nil
}

func readFolder(ctx context.Context, t *testing.T, clone string) (map[string][]byte, error) {
	t.Helper()
	root, err := os.OpenRoot(clone)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	return cloneDisk{root: root}.read(ctx, "skills")
}

func TestTheTimeToReadAFolderDoesNotGrowWithItsLevels(t *testing.T) {
	const folders = 200
	deep, flat := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(deep, "skills", strings.Repeat("a/", folders)), 0o700); err != nil {
		t.Fatal(err)
	}
	for number := range folders {
		if err := os.MkdirAll(filepath.Join(flat, "skills", strings.Repeat("a", number+1)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fastest := func(clone string) time.Duration {
		least := time.Hour
		for range 3 {
			start := time.Now()
			if _, err := readFolder(t.Context(), t, clone); err != nil {
				t.Fatal(err)
			}
			least = min(least, time.Since(start))
		}
		return least
	}
	if levels, beside := fastest(deep), fastest(flat); levels > 15*beside {
		t.Errorf("%d folders in each other take %s, and beside each other %s", folders, levels, beside)
	}
}

// endsAfter is a context that ends when somebody looked at it so many times.
type endsAfter struct {
	context.Context
	looks int
}

func (c *endsAfter) Err() error {
	if c.looks--; c.looks < 0 {
		return context.Canceled
	}
	return nil
}

func TestAFolderOfACloneIsReadOnlyUntilTheContextEnds(t *testing.T) {
	clone := t.TempDir()
	for _, name := range []string{"skills/a/b/c", "skills/d/e", "skills/f"} {
		writeConfigFile(t, clone, name, "x")
	}
	ctx := &endsAfter{t.Context(), 3}
	if files, err := readFolder(ctx, t, clone); !errors.Is(err, context.Canceled) || ctx.looks != -1 {
		t.Errorf("got %d files and %v after %d more looks, want an end at the first look after the context ends", len(files), err, -1-ctx.looks)
	}
}

func TestAFileOfACloneIsReadOnlyUpToTheLimit(t *testing.T) {
	const size = 8 * forge.MaxFolderFileBytes
	clone := t.TempDir()
	writeConfigFile(t, clone, "large", "")
	if err := os.Truncate(filepath.Join(clone, "large"), size); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(clone)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if content, found, err := contentOf(root, "large"); err != nil || len(content) != forge.MaxFolderFileBytes+1 || found != size {
		t.Errorf("got %d bytes of a file of %d and %v, want one more than the limit and the whole size", len(content), found, err)
	}
}
