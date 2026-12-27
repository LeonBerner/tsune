package apidoc

import (
	"io/fs"
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestACommentBelongsToTheDeclarationBelowIt(t *testing.T) {
	const source = `syntax = "proto3";

package tsune.v1;

// This comment stands alone.

// Work is one
// unit; { of work }.
service Work {
  // Start starts it. It fails with these codes:
  //   - NOT_FOUND when nothing
  //     has that ID
  //   - ABORTED when it ends
  //
  // Then it
  // ends.
  rpc Start(Empty) returns (stream Unit) {
    option (tsune.v1.text) = "a } b; // c";
  }
  rpc Stop(Empty) returns (Empty);
}

message Empty {}
// Unit has fields.
message Unit {
  reserved 2, 3;
  // names are by name.
  map<string, string> names = 1;

  // This one too.

  optional int64 size = 4 [jstype = JS_NUMBER];
  // kind is one of two.
  oneof kind {
    // message is a text.
    string message = 5;
  }
  // Part is inside.
  message Part {
    // name names it.
    string name = 1;
  }
}
// State is a state.
enum State {
  // STATE_NEW is new.
  STATE_NEW = 0;
}
`
	want := map[string]string{
		"Work":              "Work is one unit; { of work }.",
		"Work.Start":        "Start starts it. It fails with these codes:\n- NOT_FOUND when nothing has that ID\n- ABORTED when it ends\n\nThen it ends.",
		"Work.Stop":         "",
		"Empty":             "",
		"Unit":              "Unit has fields.",
		"Unit.names":        "names are by name.",
		"Unit.size":         "",
		"Unit.kind":         "kind is one of two.",
		"Unit.kind.message": "message is a text.",
		"Unit.Part":         "Part is inside.",
		"Unit.Part.name":    "name names it.",
		"State":             "State is a state.",
		"State.STATE_NEW":   "STATE_NEW is new.",
	}
	comments := commentsOf(source)
	for name, comment := range want {
		if got, found := comments[name]; !found || got != comment {
			t.Errorf("the comment of %s is %q (found: %v), want %q", name, got, found, comment)
		}
	}
	for name := range comments {
		if comments[name] != "" && want[name] == "" {
			t.Errorf("%s has the comment %q, want none", name, comments[name])
		}
	}
}

func TestTheSourcesHaveOnlyCommentsThatTheReaderReads(t *testing.T) {
	for file, source := range sources(t) {
		for number, line := range strings.Split(source, "\n") {
			if code, _, commented := strings.Cut(strings.TrimSpace(line), "//"); commented && code != "" || strings.Contains(code, "/*") {
				t.Errorf("%s:%d: %q has a comment that tsune api describe does not show. Put it above the declaration, with //", file, number+1, line)
			}
		}
	}
}

func sources(t *testing.T) map[string]string {
	t.Helper()
	files, err := fs.Glob(tsunev1.Source, "*.proto")
	if err != nil || len(files) == 0 {
		t.Fatalf("the program has the sources %v (%v)", files, err)
	}
	all := map[string]string{}
	for _, file := range files {
		source, err := tsunev1.Source.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		all[file] = string(source)
	}
	return all
}
