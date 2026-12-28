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
