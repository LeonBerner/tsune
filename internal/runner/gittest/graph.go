package gittest

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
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
	saveGraph(t, path, bytes.ReplaceAll(graph, trees[0], trees[1]))
}

// GraphWithNoParents writes the commit-graph of the repository in directory, where commit has no parents.
func GraphWithNoParents(t *testing.T, directory, commit string) {
	t.Helper()
	output, err := Shell(t, directory, "git commit-graph write --reachable; git rev-list --all | sort")
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	path := filepath.Join(directory, ".git", "objects", "info", "commit-graph")
	graph, err := os.ReadFile(path)
	index, entry := slices.Index(strings.Fields(output), commit), bytes.Index(graph, []byte("CDAT"))
	if err != nil || index < 0 || entry < 0 {
		t.Fatalf("err = %v, the graph does not have %s", err, commit)
	}
	const treeSize, noParent, rowSize = sha1.Size, 0x70000000, sha1.Size + 16
	row := graph[int(binary.BigEndian.Uint64(graph[entry+4:]))+rowSize*index:]
	binary.BigEndian.PutUint32(row[treeSize:], noParent)
	binary.BigEndian.PutUint32(row[treeSize+4:], noParent)
	saveGraph(t, path, graph)
}

func saveGraph(t *testing.T, path string, graph []byte) {
	t.Helper()
	sum := sha1.Sum(graph[:len(graph)-sha1.Size])
	copy(graph[len(graph)-sha1.Size:], sum[:])
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, graph, 0o600); err != nil {
		t.Fatal(err)
	}
}
