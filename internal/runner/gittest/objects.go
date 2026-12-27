package gittest

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ObjectWithOtherContent makes every object of the repository in directory a file of its own, and gives
// the object id the content of the object now.
func ObjectWithOtherContent(t *testing.T, directory, id, now string) {
	t.Helper()
	if output, err := Shell(t, directory, `
objects=$(git rev-parse --git-path objects)
mkdir "$PACKS/all"
for file in "$objects"/pack/*; do [ ! -e "$file" ] || mv "$file" "$PACKS/all"; done
for pack in "$PACKS"/all/*.pack; do [ ! -e "$pack" ] || git unpack-objects -q < "$pack"; done
file() { echo "$objects/$(echo "$1" | cut -c 1-2)/$(echo "$1" | cut -c 3-)"; }
rm -f "$(file "$ID")"
cp "$(file "$NOW")" "$(file "$ID")"
kind=$(git cat-file -t "$NOW")
git cat-file "$kind" "$ID" > "$PACKS/id"; git cat-file "$kind" "$NOW" > "$PACKS/now"; cmp "$PACKS/id" "$PACKS/now"
`, "PACKS="+t.TempDir(), "ID="+id, "NOW="+now); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

// PackedObjectWithOtherContent puts every object into one pack. Then the index of the pack, or the
// multi-pack index, gives the place of the object now for the object id.
func PackedObjectWithOtherContent(t *testing.T, directory, id, now string, multi bool) {
	t.Helper()
	output, err := Shell(t, directory, `
git update-ref refs/tsune-test/now "$NOW"
git repack -adfq --depth=0 --window=0
[ "$MULTI" = false ] || git multi-pack-index write
git rev-parse --path-format=absolute --git-path objects
`, "NOW="+now, "MULTI="+map[bool]string{true: "true", false: "false"}[multi])
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	pack := filepath.Join(strings.TrimSpace(output), "pack")
	path := filepath.Join(pack, "multi-pack-index")
	if !multi {
		found, err := filepath.Glob(filepath.Join(pack, "*.idx"))
		if err != nil || len(found) != 1 {
			t.Fatalf("the packs have the indexes %v, %v", found, err)
		}
		path = found[0]
	}
	index, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	number := func(at int) int { return int(binary.BigEndian.Uint32(index[at:])) }
	const name, header, fanout = 20, 8, 1024
	names, count, width := header+fanout, number(header+fanout-4), 4
	places := names + count*(name+4)
	if multi {
		width = 8
		for chunk := range int(index[6]) {
			entry := 12 + 12*chunk
			start := int(binary.BigEndian.Uint64(index[entry+4:]))
			switch string(index[entry : entry+4]) {
			case "OIDF":
				count = number(start + fanout - 4)
			case "OIDL":
				names = start
			case "OOFF":
				places = start
			}
		}
	}
	place := func(id string) []byte {
		wanted, err := hex.DecodeString(id)
		if err != nil {
			t.Fatal(err)
		}
		for row := range count {
			if bytes.Equal(index[names+name*row:names+name*(row+1)], wanted) {
				return index[places+width*row : places+width*(row+1)]
			}
		}
		t.Fatalf("the index has no %s", id)
		return nil
	}
	copy(place(id), slices.Clone(place(now)))
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, index, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := Shell(t, directory, `kind=$(git cat-file -t "$NOW"); git cat-file "$kind" "$ID" > "$FOLDER/id"; git cat-file "$kind" "$NOW" > "$FOLDER/now"; cmp "$FOLDER/id" "$FOLDER/now"`, "FOLDER="+t.TempDir(), "ID="+id, "NOW="+now); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}
