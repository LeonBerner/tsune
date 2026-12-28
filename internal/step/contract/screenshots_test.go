package contract

import (
	"strings"
	"testing"
)

func TestRouteScreensMustBeScreenshotsAPullRequestCanShow(t *testing.T) {
	screen := func(name, light, dark string) string {
		return `{"name":"` + name + `","light":"` + light + `","dark":"` + dark + `"}`
	}
	many := strings.Repeat(screen("S", "a-light.png", "a-dark.png")+",", maxScreens) + screen("S", "b-light.png", "b-dark.png")
	for _, test := range []struct{ screens, want string }{
		{screen("", "a-light.png", "a-dark.png"), "route.json screen 1 has no name"},
		{screen(strings.Repeat("n", maxScreenNameRunes+1), "a-light.png", "a-dark.png"), "route.json screen 1 has a name longer than 80 characters"},
		{screen("Jobs", "../jobs.png", "a-dark.png"), `route.json screen 1 names the screenshot "../jobs.png", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "shots/jobs.png", "a-dark.png"), `route.json screen 1 names the screenshot "shots/jobs.png", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "jobs.jpg", "a-dark.png"), `route.json screen 1 names the screenshot "jobs.jpg", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "a-light.png", ""), `route.json screen 1 names the screenshot "", which is not a PNG file name such as jobs-light.png`},
		{screen("Jobs", "a.png", "b.png") + "," + screen("Runs", "c.png", "a.png"), `route.json names the screenshot "a.png" twice`},
		{many, "route.json lists more than 10 screens"},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"c.png"}`, "route.json screen 1 has a before_light or a before_dark without the other"},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"../c.png","before_dark":"d.png"}`, `route.json screen 1 names the screenshot "../c.png", which is not a PNG file name such as jobs-light.png`},
		{`{"name":"Jobs","light":"a.png","dark":"b.png","before_light":"c.png","before_dark":"a.png"}`, `route.json names the screenshot "a.png" twice`},
	} {
		control := routeIn(t, `{"playbook":"frontend","reason":"r","screens":[`+test.screens+`]}`)
		if _, err := ReadRoute(control); err == nil || err.Error() != test.want {
			t.Errorf("screens %s: err = %v, want %s", test.screens, err, test.want)
		}
	}
}
