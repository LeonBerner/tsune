package jobwords

import (
	"maps"
	"slices"
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

// PlannedLine is a line about a job that an approval starts. Its text can hold escape sequences of an agent, so clean it, and
// start no line of the screen with it.
type PlannedLine struct {
	Depth int
	Text  string
}

// PlannedInFull has each field that the server sends, because a person approves the jobs and not a summary of them.
func PlannedInFull(jobs []*tsunev1.PlannedJob) []PlannedLine { return plannedInFull(0, "", jobs) }

func plannedInFull(depth int, when string, jobs []*tsunev1.PlannedJob) (lines []PlannedLine) {
	for _, job := range jobs {
		add := func(text string) { lines = append(lines, PlannedLine{depth + 1, text}) }
		lines = append(lines, PlannedLine{depth, when + job.GetRepo()})
		if job.GetTitle() != "" {
			add("title: " + job.GetTitle())
		}
		if job.GetPipeline() != "" {
			add("pipeline: " + job.GetPipeline())
		}
		for _, name := range slices.Sorted(maps.Keys(job.GetVars())) {
			add("input: " + name + "=" + job.GetVars()[name])
		}
		for line := range strings.SplitSeq(strings.TrimSpace(job.GetPrompt()), "\n") {
			add("> " + line)
		}
		lines = append(lines, plannedInFull(depth+1, "when its pull request opens: ", job.GetOnPr())...)
		lines = append(lines, plannedInFull(depth+1, "when its pull request merges: ", job.GetOnMerge())...)
	}
	return lines
}
