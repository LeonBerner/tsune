package factory

import (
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
	want := `the agents, skills and pipelines in .tsune/ must have at most 1024 KiB together, names included, and they have 1225 KiB: the largest file is ".tsune/skills/house/logo.png" with 1024 KiB`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

func TestDamagedRepositoryFilesAreNotGivenToAJob(t *testing.T) {
	store, db := openStore(t, nil)
	files, err := store.ForRepository(map[string]string{"agents/implement.md": "Work."})
	if err != nil {
		t.Fatal(err)
	}
	useSnapshot(t, store, db, files.Hash(), []byte(`[{"name":"YQ==","content":"Yg=="}]`))
	if got, err := store.RepositoryFiles(t.Context(), files.Hash()); err == nil {
		t.Fatalf("files = %q, want an error", got)
	}
}
