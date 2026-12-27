package tui

import (
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

// plannedOf is nil if the server names no job that an approval starts.
func plannedOf(gate *tsunev1.Gate) *textView {
	var lines []textLine
	add := func(kind lineKind, depth int, text string) {
		lines = append(lines, textLine{kind: kind, depth: depth, text: text, ascii: isPlainASCII(text)})
	}
	for _, trigger := range gate.GetTriggers() {
		jobs, file := counted(len(trigger.GetJobs()), "job", "jobs"), ""
		switch {
		case trigger.GetMissing():
			jobs, file = "not known", "From "+trigger.GetFrom()+", but no step wrote this file yet"
		case trigger.GetInvalid() != "":
			jobs, file = "not known", "From "+trigger.GetFrom()+", but this file is not valid now: "+trigger.GetInvalid()
		}
		// The name stands last, so that a cut heading keeps the number of jobs.
		add(headingInOneRow, 0, "The jobs   "+jobs+", step "+oneLine(trigger.GetStep()))
		if file != "" {
			add(quoteLine, 0, subjectInFull(file))
		}
		for _, line := range jobwords.PlannedInFull(trigger.GetJobs()) {
			text := line.Text
			if isOfRequest := line.Depth > 0 && strings.HasPrefix(text, "> "); isOfRequest {
				text = strings.TrimSuffix(text, "\r")
			}
			add(quoteLine, line.Depth, subjectInFull(text))
		}
		add(plainLine, 0, "")
	}
	if lines == nil {
		return nil
	}
	return &textView{lines: lines}
}
