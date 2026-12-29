package contract

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func screenshotsIn(t *testing.T, body string) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, ScreenshotsFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestScreensMustBeScreenshotsAPullRequestCanShow(t *testing.T) {
	screen := func(name, light, dark string) string {
		return `{"name":"` + name + `","light":"` + light + `","dark":"` + dark + `"}`
	}
	many := strings.Repeat(screen("S", "a-light.png", "a-dark.png")+",", maxScreens) + screen("S", "b-light.png", "b-dark.png")
	for _, test := range []struct{ screens, want string }{
		{screen("", "a-light.png", "a-dark.png"), "screenshots.json screen 1 has no name"},
		{screen(strings.Repeat("n", maxScreenNameRunes+1), "a-light.png", "a-dark.png"), "screenshots.json screen 1 has a name longer than 80 characters"},
		{screen("Jobs", "../jobs.png", "a-dark.png"), `screenshots.json screen 1 names the screenshot "../jobs.png", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "shots/jobs.png", "a-dark.png"), `screenshots.json screen 1 names the screenshot "shots/jobs.png", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "jobs.jpg", "a-dark.png"), `screenshots.json screen 1 names the screenshot "jobs.jpg", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "a-light.png", ""), `screenshots.json screen 1 names the screenshot "", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "a.png", "b.png") + "," + screen("Runs", "c.png", "a.png"), `screenshots.json names the screenshot "a.png" twice`},
		{many, "screenshots.json lists more than 10 screens"},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"c.png"}`, "screenshots.json screen 1 has a before_light or a before_dark without the other"},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"../c.png","before_dark":"d.png"}`, `screenshots.json screen 1 names the screenshot "../c.png", which is not a PNG file name such as jobs-light.png`},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"c.png","before_dark":"a.png"}`, `screenshots.json names the screenshot "a.png" twice`},
	} {
		if _, err := ReadScreens(screenshotsIn(t, `{"screens":[`+test.screens+`]}`)); err == nil || err.Error() != test.want {
			t.Errorf("screens %s: err = %v, want %s", test.screens, err, test.want)
		}
	}
}

func TestReadScreensTakesOneObjectWithTheListOfScreens(t *testing.T) {
	jobs := Screen{Name: "Jobs board", Light: "a.png", Dark: "b.png", BeforeLight: "c.png", BeforeDark: "d.png"}
	for _, test := range []struct {
		name, body string
		want       []Screen
		wantErr    string
	}{
		{name: "a screen", body: `{"screens":[{"name":" Jobs\n  board ","light":"a.png","dark":"b.png","before_light":"c.png","before_dark":"d.png"}]}`, want: []Screen{jobs}},
		{name: "no screens", body: `{"screens":[]}`},
		{name: "not JSON", body: `screens: []`, wantErr: "screenshots.json is not valid JSON"},
		{name: "empty", body: ``, wantErr: "screenshots.json is not valid JSON"},
		{name: "a bare list", body: `[]`, wantErr: "screenshots.json is not valid JSON"},
		{name: "unknown field", body: `{"screens":[],"playbook":"frontend"}`, wantErr: `unknown field "playbook"`},
		{name: "two objects", body: `{"screens":[]} {"screens":[]}`, wantErr: "screenshots.json must hold one JSON object"},
		{name: "file too big", body: `{"screens":[]}` + strings.Repeat(" ", 64<<10), wantErr: "screenshots.json is larger than 64 KiB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ReadScreens(screenshotsIn(t, test.body))
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("ReadScreens = %+v, %v, want an error that says %q", got, err, test.wantErr)
				}
				return
			}
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("ReadScreens = %+v, %v, want %+v", got, err, test.want)
			}
		})
	}
	if got, err := ReadScreens(t.TempDir()); err != nil || got != nil {
		t.Fatalf("ReadScreens without a file = %+v, %v", got, err)
	}
}
