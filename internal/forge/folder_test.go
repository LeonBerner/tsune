package forge

import (
	"fmt"
	"strings"
	"testing"
)

func file(path string, size int64) TreeEntry {
	return TreeEntry{Path: path, Type: "blob", Mode: "100644", ID: path, Size: size}
}

func TestListingTakesAFolderAtItsLimitsAndNotOneMore(t *testing.T) {
	many, large := NewListing(".tsune"), NewListing(".tsune")
	for index := range MaxFolderFiles {
		if err := many.Add(file(fmt.Sprint(index), 0)); err != nil {
			t.Fatal(err)
		}
	}
	for index := range MaxFolderBytes / MaxFolderFileBytes {
		if err := large.Add(file(fmt.Sprint(index), MaxFolderFileBytes)); err != nil {
			t.Fatal(err)
		}
	}
	for name, err := range map[string]error{
		"a file more":     many.Add(file("more", 0)),
		"a byte more":     large.Add(file("more", 1)),
		"too large alone": NewListing(".tsune").Add(file("more", MaxFolderFileBytes+1)),
	} {
		if !IsPermanent(err) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}
}

func TestListingRefusesAPathThatCouldLeaveTheFolderOrHideAFile(t *testing.T) {
	for _, path := range []string{"../x", "a/../../x", "/x", "", ".", "a\xff"} {
		if err := NewListing(".tsune").Add(file(path, 1)); !IsPermanent(err) {
			t.Errorf("%q: err = %v, want a refusal", path, err)
		}
	}
	listing := NewListing(".tsune")
	if err := listing.Add(file("x", 1)); err != nil {
		t.Fatal(err)
	}
	if err := listing.Add(file("x", 1)); !IsPermanent(err) {
		t.Errorf("the same path twice: err = %v, want a refusal", err)
	}
}

func TestListingTakesOnlyTheContentThatTheIDNames(t *testing.T) {
	for _, id := range []string{
		"ce013625030ba8dba906f756967f9e9ca394464a",
		"2cf8d83d9ee29543b34a87727421fdecb7e3f3a183d337639025de576db9ebb4",
	} {
		listing := NewListing(".tsune")
		if err := listing.Add(TreeEntry{Path: "x", Type: "blob", Mode: "100755", ID: id, Size: 6}); err != nil {
			t.Fatal(err)
		}
		if files, err := listing.Files(map[string][]byte{id: []byte("hello\n")}); err != nil || string(files["x"]) != "hello\n" {
			t.Errorf("Files = %q, %v", files, err)
		}
		for _, content := range []string{"", "hello", "hallo\n"} {
			if _, err := listing.Files(map[string][]byte{id: []byte(content)}); !IsPermanent(err) || !strings.Contains(err.Error(), ".tsune/x") {
				t.Errorf("Files with %q: err = %v, want a refusal that names the file", content, err)
			}
		}
	}
}
