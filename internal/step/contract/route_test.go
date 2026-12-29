package contract

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/skills"
)

func routeIn(t *testing.T, body string) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, RouteFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func jsonList(item string, n int) string {
	return "[" + strings.TrimSuffix(strings.Repeat(item+",", n), ",") + "]"
}

func TestReadRouteTakesOnlyAWellFormedRoute(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       Route
		wantErr    string
	}{
		{
			name: "full",
			body: `{"playbook":"bug-fix","reason":"  The export\n  dropped   its last row. ","principles":["fix-root-causes","show-the-check-fails"],"checks":["go test   ./...","just\tlint"]}`,
			want: Route{Playbook: "bug-fix", Reason: "The export dropped its last row.", Principles: []Principle{"fix-root-causes", "show-the-check-fails"}, Checks: []string{"go test ./...", "just lint"}},
		},
		{
			name: "minimal",
			body: `{"playbook":"investigation","reason":"A question, not a change."}`,
			want: Route{Playbook: "investigation", Reason: "A question, not a change."},
		},
		{
			name: "at every limit",
			body: `{"playbook":"feature","reason":"` + strings.Repeat("é", 300) + `","checks":` + jsonList(`"`+strings.Repeat("é", 200)+`"`, 20) + `}`,
			want: Route{Playbook: "feature", Reason: strings.Repeat("é", 300), Checks: slices.Repeat([]string{strings.Repeat("é", 200)}, 20)},
		},
		{name: "not JSON", body: `playbook: bug-fix`, wantErr: "route.json is not valid JSON"},
		{name: "unknown field", body: `{"playbook":"bug-fix","reason":"r","confidence":"high"}`, wantErr: `unknown field "confidence"`},
		{name: "screens", body: `{"playbook":"frontend","reason":"r","screens":[]}`, wantErr: `unknown field "screens"`},
		{name: "two objects", body: `{"playbook":"bug-fix","reason":"r"} {"playbook":"feature","reason":"r"}`, wantErr: "route.json must hold one JSON object"},
		{name: "no playbook", body: `{"reason":"r"}`, wantErr: "route.json has no playbook"},
		{name: "unknown playbook", body: `{"playbook":"hotfix","reason":"r"}`, wantErr: `route.json has an unknown playbook "hotfix"`},
		{name: "unknown principle", body: `{"playbook":"bug-fix","reason":"r","principles":["move-fast"]}`, wantErr: `route.json has an unknown principle "move-fast"`},
		{name: "duplicate principle", body: `{"playbook":"bug-fix","reason":"r","principles":["fix-root-causes","prove-it-works","fix-root-causes"]}`, wantErr: `route.json names the principle "fix-root-causes" twice`},
		{name: "no reason", body: `{"playbook":"bug-fix","reason":" \n\t "}`, wantErr: "route.json has no reason"},
		{name: "reason too long", body: `{"playbook":"bug-fix","reason":"` + strings.Repeat("é", 301) + `"}`, wantErr: "route.json reason is longer than 300 characters"},
		{name: "too many checks", body: `{"playbook":"bug-fix","reason":"r","checks":` + jsonList(`"go test ./..."`, 21) + `}`, wantErr: "route.json has more than 20 checks"},
		{name: "empty check", body: `{"playbook":"bug-fix","reason":"r","checks":["go test ./...","  "]}`, wantErr: "route.json check 2 is empty"},
		{name: "check too long", body: `{"playbook":"bug-fix","reason":"r","checks":["` + strings.Repeat("é", 201) + `"]}`, wantErr: "route.json check 1 is longer than 200 characters"},
		{name: "file too big", body: `{"playbook":"bug-fix","reason":"r"}` + strings.Repeat(" ", 64<<10), wantErr: "route.json is larger than 64 KiB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ReadRoute(routeIn(t, test.body))
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("ReadRoute = %+v, %v, want an error that says %q", got, err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Playbook != test.want.Playbook || got.Reason != test.want.Reason || !slices.Equal(got.Principles, test.want.Principles) || !slices.Equal(got.Checks, test.want.Checks) {
				t.Fatalf("ReadRoute = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReadRouteWithoutAFileIsErrNoRoute(t *testing.T) {
	if _, err := ReadRoute(t.TempDir()); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("ReadRoute = %v, want ErrNoRoute", err)
	}
}

func TestReportRouteGivesTheRouteWithItsTitlesOrWhyItIsNotValid(t *testing.T) {
	body := `{"playbook":"bug-fix","reason":" The handler  returned 500. ","principles":["fix-root-causes","show-the-check-fails"],` +
		`"checks":["go test ./..."]}`
	got := ReportRoute([]byte(body))
	want := runnerv1.Route{
		Playbook:      "bug-fix",
		PlaybookTitle: "Bug fix",
		Reason:        "The handler returned 500.",
		Principles:    []runnerv1.RoutePrinciple{{Name: "fix-root-causes", Title: "Fix root causes"}, {Name: "show-the-check-fails", Title: "Show the check fails"}},
		Checks:        []string{"go test ./..."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReportRoute = %+v, want %+v", got, want)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("a route ReportRoute gives fails Validate: %v", err)
	}

	invalid := ReportRoute([]byte(`{"playbook":"` + strings.Repeat("x", 60<<10) + `","reason":"r"}`))
	if invalid.Playbook != "" || !strings.HasPrefix(invalid.Invalid, "route.json has an unknown playbook") || utf8.RuneCountInString(invalid.Invalid) > maxNoteRunes+1 {
		t.Fatalf("ReportRoute of an unknown playbook = %.200q", invalid.Invalid)
	}
	if err := invalid.Validate(); err != nil {
		t.Fatalf("an invalid route ReportRoute gives fails Validate: %v", err)
	}
	if empty := ReportRoute(nil); empty.Invalid == "" {
		t.Fatalf("ReportRoute of an empty route.json = %+v, want why it is not valid", empty)
	}
}

func TestRouteNamesMatchTheCoreSkill(t *testing.T) {
	matchSkillFiles(t, "core/playbooks", playbooks)
	matchSkillFiles(t, "core/references/principles", principles)
}

func matchSkillFiles[Name ~string](t *testing.T, folder string, names map[Name]string) {
	t.Helper()
	entries, err := fs.ReadDir(skills.Files, folder)
	if err != nil {
		t.Fatal(err)
	}
	files := map[Name]bool{}
	for _, entry := range entries {
		base, ok := strings.CutSuffix(entry.Name(), ".md")
		if entry.IsDir() || !ok {
			continue
		}
		name := Name(base)
		files[name] = true
		content, err := fs.ReadFile(skills.Files, folder+"/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		heading, _, _ := strings.Cut(string(content), "\n")
		title, wanted := names[name]
		switch {
		case !wanted:
			t.Errorf("%s/%s has no title in route.go, so route.json cannot name it", folder, entry.Name())
		case heading != "# "+title:
			t.Errorf("%s/%s starts with %q, but route.go titles it %q", folder, entry.Name(), heading, title)
		}
	}
	for name := range names {
		if !files[name] {
			t.Errorf("route.json may name %q, which has no file in skills/%s", name, folder)
		}
	}
}
