package jobwords

import (
	"fmt"
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestAPlannedJobHasItsWholeRequestItsInputsAndTheJobsThatFollow(t *testing.T) {
	jobs := []*tsunev1.PlannedJob{{
		Repo: "acme/web", Title: "Use the new API", Prompt: "\nUse it.\n\n  Then delete the old one.\n", Pipeline: "careful", Vars: map[string]string{"target": "PRODUCTION", "level": "a\nb"},
		OnMerge: []*tsunev1.PlannedJob{{Repo: "acme/last", Prompt: "Clean up."}},
		OnPr:    []*tsunev1.PlannedJob{{Repo: "acme/docs", Prompt: "Write.\nName the author.", OnMerge: []*tsunev1.PlannedJob{{Repo: "acme/site", Prompt: "Publish."}}}},
	}, {Repo: "acme/app", Prompt: "The second one."}}
	var got strings.Builder
	for _, line := range PlannedInFull(jobs) {
		fmt.Fprintf(&got, "%d %q\n", line.Depth, line.Text)
	}
	want := `0 "acme/web"
1 "title: Use the new API"
1 "pipeline: careful"
1 "input: level=a\nb"
1 "input: target=PRODUCTION"
1 "> Use it."
1 "> "
1 ">   Then delete the old one."
1 "when its pull request opens: acme/docs"
2 "> Write."
2 "> Name the author."
2 "when its pull request merges: acme/site"
3 "> Publish."
1 "when its pull request merges: acme/last"
2 "> Clean up."
0 "acme/app"
1 "> The second one."
`
	if got.String() != want {
		t.Errorf("the jobs are\n%s\nwant\n%s", got.String(), want)
	}
	if lines := PlannedInFull(nil); len(lines) != 0 {
		t.Errorf("no job has the lines %v", lines)
	}
}
