package jobwords

import (
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestAFileSaysOnlyWhatAPersonMustKnowOfItsMode(t *testing.T) {
	for _, test := range []struct{ old, new, want string }{
		{"100644", "100755", "This is now a program"},
		{"100755", "100644", "This is no longer a program"},
		{"100755", "100755", ""},
		{"", "100755", "This is a program"},
		{"100755", "", "This was a program"},
		{"120000", "120000", "This is a link"},
		{"", "100644", ""},
		{"", "", ""},
	} {
		if got := FileType(&tsunev1.FileChange{OldMode: test.old, NewMode: test.new}); got != test.want {
			t.Errorf("%q to %q says %q, want %q", test.old, test.new, got, test.want)
		}
	}
	renamed := &tsunev1.FileChange{Kind: tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED, OldMode: "100644", NewMode: "100755"}
	if got, want := FileType(renamed), "This is now a program"; got != want {
		t.Errorf("a renamed file says %q, want %q", got, want)
	}
}
