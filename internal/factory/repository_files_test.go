package factory

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTheFilesOfARepositoryHaveALimit(t *testing.T) {
	store, _ := openStore(t, nil)
	const first, second = "agents/a.md", "skills/b/SKILL.md"
	half := strings.Repeat("a", MaxRepositoryFiles/2-len(first))
	most := map[string]string{first: half, second: strings.Repeat("b", MaxRepositoryFiles/2-len(second))}
	if files, err := store.ForRepository(most); err != nil || files.Hash() == "" {
		t.Fatalf("files of %d bytes with their names: hash %q, err = %v, want them taken", MaxRepositoryFiles, files.Hash(), err)
	}
	most[second] += "b"
	if _, err := store.ForRepository(most); err == nil {
		t.Fatal("files one byte over the limit were taken")
	}
}

func TestFilesOverTheLimitAreRefusedWithTheirSizeAndTheLargestFile(t *testing.T) {
	store, _ := openStore(t, nil)
	_, err := store.ForRepository(map[string]string{
		"agents/implement.md":   "Work.",
		"skills/house/logo.png": strings.Repeat("a", MaxRepositoryFiles),
		"skills/house/SKILL.md": strings.Repeat("b", 200<<10),
	})
	want := `the agents, skills and pipelines in .tsune/ must have at most 4096 KiB together, names included, and they have 4297 KiB: the largest file is ` + "`.tsune/skills/house/logo.png`" + ` with 4096 KiB`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

func TestDamagedRepositoryFilesAreNotGivenToAJob(t *testing.T) {
	const changed, notJSON = `[{"name":"YQ==","content":"Yg=="}]`, "not JSON"
	store, db := openStore(t, nil)
	files, err := store.ForRepository(map[string]string{"agents/implement.md": "Work."})
	if err != nil {
		t.Fatal(err)
	}
	useSnapshot(t, store, db, files.Hash(), []byte(changed))
	useSnapshot(t, store, db, hashOf([]byte(notJSON)), []byte(notJSON))
	for _, hash := range []string{files.Hash(), hashOf([]byte(notJSON))} {
		if got, err := store.RepositoryFiles(t.Context(), hash); !errors.Is(err, ErrDamaged) || errors.Is(err, ErrNotFound) {
			t.Errorf("files = %q, %v, want %v", got, err, ErrDamaged)
		}
	}
	if _, err := store.RepositoryFiles(t.Context(), "gone"); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrDamaged) {
		t.Errorf("err = %v, want %v", err, ErrNotFound)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := store.RepositoryFiles(stopped, files.Hash()); err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrDamaged) {
		t.Errorf("err = %v, want the error of the database", err)
	}
}
