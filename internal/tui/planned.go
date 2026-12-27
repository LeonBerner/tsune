package tui

import (
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

// plannedOf is nil if an approval starts no job.
func plannedOf(gate *tsunev1.Gate) *textView {
	var lines []textLine
	add := func(kind lineKind, depth int, text string) {
		text = subjectInFull(strings.TrimSuffix(text, "\r"))
		lines = append(lines, textLine{kind: kind, depth: depth, text: text, ascii: isPlainASCII(text)})
	}
	for _, trigger := range gate.GetTriggers() {
		add(quoteLine, 0, "Starts: "+jobwords.TriggerText(trigger))
		for _, line := range jobwords.PlannedInFull(trigger.GetJobs()) {
			add(quoteLine, line.Depth+1, line.Text)
		}
		add(plainLine, 0, "")
	}
	if lines == nil {
		return nil
	}
	return &textView{lines: lines}
}
