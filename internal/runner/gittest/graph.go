package gittest

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// GraphWithOtherTree writes the commit-graph of the repository in directory and puts now in the
// place of the tree of commit.
func GraphWithOtherTree(t *testing.T, directory, commit, now string) {
	t.Helper()
	output, err := Shell(t, directory, `git commit-graph write --reachable; git rev-parse "$COMMIT^{tree}" "$NOW"`, "COMMIT="+commit, "NOW="+now)
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	var trees [][]byte
	for line := range strings.FieldsSeq(output) {
		tree, err := hex.DecodeString(line)
		if err != nil {
			t.Fatal(err)
		}
		trees = append(trees, tree)
	}
	path := filepath.Join(directory, ".git", "objects", "info", "commit-graph")
	graph, err := os.ReadFile(path)
	if err != nil || len(trees) != 2 || !bytes.Contains(graph, trees[0]) {
		t.Fatalf("err = %v, the graph does not have the tree of %s", err, commit)
	}
	graph = bytes.ReplaceAll(graph, trees[0], trees[1])
	sum := sha1.Sum(graph[:len(graph)-sha1.Size])
	copy(graph[len(graph)-sha1.Size:], sum[:])
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, graph, 0o600); err != nil {
		t.Fatal(err)
	}
}
