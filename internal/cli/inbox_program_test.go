package cli

import (
	"slices"
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

func (p *programOnTerminal) wantOpen(t *testing.T, title string, also ...string) {
	t.Helper()
	p.wantSoon(t, "the open job "+title+" with "+strings.Join(also, " and "), func(shown terminaltest.Display) bool {
		return slices.ContainsFunc(shown.Lines, func(line string) bool { return strings.TrimRight(line, " ") == "  "+title }) &&
			!slices.ContainsFunc(also, func(text string) bool { return !strings.Contains(shown.Text(), text) })
	})
}

func TestTheInboxOfTheProgramFollowsTheServer(t *testing.T) {
	ownTerminal(t)
	first, second, third := waitingJob("j_1", "First job"), waitingJob("j_2", "Second job"), waitingJob("j_3", "Third job")
	plane := newInboxPlane(first, second)
	url := httptestServer(t, plane.handler())
	program := openProgram(t, 80, 24, "--url", url, "--token", secretToken)
	program.wantOpen(t, "First job", "Kit needs you.", "2 jobs wait for your answer", url, "Then 1", "Approve?     Second job")

	plane.set(func() { plane.jobs = []*tsunev1.Job{second, third} })
	plane.says("j_1")
	program.wantOpen(t, "First job", "Somebody answered this job", "Approve?     Second job", "Approve?     Third job")
	program.Type(t, "x")
	program.wantOpen(t, "Second job", "Then 1", "Approve?     Third job")
	program.Type(t, "1")
	program.wantOpen(t, "Third job", "Then 1", "Approve?     Second job")
	program.quit(t)
}

func TestTheProgramKeepsTheListWhenTheConnectionIsLost(t *testing.T) {
	ownTerminal(t)
	plane := newInboxPlane(waitingJob("j_1", "First job"), waitingJob("j_2", "Second job"))
	url := httptestServer(t, plane.handler())
	program := openProgram(t, 80, 24, "--url", url, "--token", secretToken)
	program.wantOpen(t, "First job", "Approve?     Second job")

	plane.goesDown()
	program.wantOpen(t, "First job", "No connection for", "Approve?     Second job")
	program.Type(t, "1")
	program.wantOpen(t, "Second job", "No connection for", "Approve?     First job")

	plane.set(func() { plane.down = false })
	program.wantOpen(t, "Second job", url)
	program.quit(t)
}
