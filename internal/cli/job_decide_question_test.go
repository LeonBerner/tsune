package cli

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

const roomy = 240

func shownToAPerson(t *testing.T, plane *decisionsPlane, columns int, args ...string) string {
	t.Helper()
	url := plane.serve(t).URL
	got, screen := askedPerson{columns: columns, typed: "n\n"}.decides(t, url, args...)
	if got.code != 4 || strings.Count(screen, asksHere) == 0 {
		t.Fatalf("got %+v, want a question and exit code 4 after a no; the terminal shows:\n%s", got, screen)
	}
	plane.requireNothing(t)
	return screen
}

func requireLine(t *testing.T, text string, parts ...string) {
	t.Helper()
	for line := range strings.Lines(text) {
		if !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(strings.ToLower(line), strings.ToLower(part)) }) {
			return
		}
	}
	t.Errorf("want one line with %q in:\n%s", parts, text)
}

func requireCounts(t *testing.T, text, path string, added, removed int) {
	t.Helper()
	counts := regexp.MustCompile(fmt.Sprintf(`\+%d\b.*[-−]%d\b`, added, removed))
	for line := range strings.Lines(text) {
		if strings.Contains(line, path) && counts.MatchString(line) {
			return
		}
	}
	t.Errorf("want one line with %s and its +%d -%d in:\n%s", path, added, removed, text)
}

func TestTheQuestionComesAfterAllThatItIsAbout(t *testing.T) {
	for name, call := range decisionCases() {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(call.page())
			url := plane.serve(t).URL
			_, screen := askedPerson{columns: roomy, typed: "n\n"}.decides(t, url, call.args()...)
			want := []string{"Add a retry", jobID, "owner/repo", url + "/#/jobs/" + jobID, call.read}
			switch name {
			case "held push":
				want = append(want, "publish", "changes protected path go.mod", "changes protected path .github/ci.yml")
			default:
				want = append(want, "approve-spec", "Build this spec?", "It adds a retry.", "It changes 3 files.", judgedCommit[:7], "Try again", "retry.go")
			}
			if name == "send-back" {
				want = append(want, "build")
			}
			before, _, _ := strings.Cut(screen, asksHere)
			question := before[strings.LastIndex(before, "\n")+1:]
			requireSays(t, strings.TrimSuffix(before, question), want...)
			verb := map[string]string{"approve": "approve", "deny": "deny", "send-back": "back", "held push": "allow"}[name]
			requireSays(t, question, verb, jobID)

			piped := decideAt(t, url, call.args("--yes")...)
			requireSays(t, piped.stderr, want...)
		})
	}
}

func TestTheQuestionOfAGateShowsEachFileAndItsLines(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	picture := changedFile("logo.png", addedFile)
	picture.Hunks, picture.Binary = nil, true
	moved := changedFile("new/name.go", renamedFile, "+one")
	moved.OldPath = "old/name.go"
	twoHunks := changedFile("config.go", modifiedFile, " same", "+one", "+++two", "-gone", "\\ No newline at end of file")
	twoHunks.Hunks = append(twoHunks.Hunks, &tsunev1.DiffHunk{Lines: []string{"---x", "-y", "+z"}})
	plane.shown.Commits = []*tsunev1.CommitChange{
		{Sha: judgedCommit, Subject: "First work", Files: []*tsunev1.FileChange{twoHunks, moved}},
		{Sha: nextCommit, Subject: "Nothing in it"},
	}
	plane.shown.Uncommitted = []*tsunev1.FileChange{changedFile("gone.go", deletedFile, "-a", "-b"), picture}

	for _, name := range atGate {
		screen := shownToAPerson(t, plane, roomy, decisionCases()[name].args()...)
		requireLine(t, screen, judgedCommit[:7], "First work")
		requireLine(t, screen, nextCommit[:7], "Nothing in it")
		requireCounts(t, screen, "config.go", 3, 3)
		requireCounts(t, screen, "new/name.go", 1, 0)
		requireLine(t, screen, "new/name.go", "old/name.go")
		requireCounts(t, screen, "gone.go", 0, 2)
		requireLine(t, screen, "gone.go", "deleted")
		requireLine(t, screen, "logo.png", "binary")
		requireSays(t, screen, "not committed")
	}
}

func TestTheQuestionSaysThatAFileIsAProgramOrALink(t *testing.T) {
	word := regexp.MustCompile(`(?i)program|link|submodule`)
	for name, test := range map[string]struct {
		file     *tsunev1.FileChange
		old, new string
		want     []string
	}{
		"becomes a program": {changedFile("run.sh", modifiedFile), "100644", "100755", []string{"program"}},
		"a new program":     {changedFile("run.sh", addedFile, "+a"), "", "100755", []string{"program"}},
		"a link":            {changedFile("notes.md", addedFile, "+docs/guide.md", "\\ No newline at end of file"), "", "120000", []string{"link", "docs/guide.md"}},
		"a submodule":       {changedFile("lib", modifiedFile, "-Subproject commit "+judgedCommit, "+Subproject commit "+nextCommit), "160000", "160000", []string{"submodule"}},
		"an ordinary file":  {changedFile("notes.md", modifiedFile, "-a", "+b"), "100644", "100644", nil},
	} {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(atAGateToDecide())
			test.file.OldMode, test.file.NewMode = test.old, test.new
			plane.shown.Commits, plane.shown.Uncommitted = nil, []*tsunev1.FileChange{test.file}
			screen := shownToAPerson(t, plane, roomy, "approve", jobID)
			requireSays(t, screen, test.want...)
			if found := word.FindString(screen); test.want == nil && found != "" {
				t.Errorf("the question says %q about an ordinary file:\n%s", found, screen)
			}
		})
	}
}

func TestTheQuestionNamesOnlyAWholeTargetOfALink(t *testing.T) {
	const noEnd, unknown = "\\ No newline at end of file", "cannot show where it leads"
	for name, test := range map[string]struct {
		lines []string
		want  string
	}{
		"another target":          {[]string{"-before.md", noEnd, "+after.md", noEnd}, "a link to after.md"},
		"more than one line":      {[]string{"+one.md", "+two.md", noEnd}, unknown},
		"a line break at the end": {[]string{"+one.md"}, unknown},
		"a carriage return":       {[]string{"+one.md\r", noEnd}, unknown},
		"a blank target":          {[]string{"+\u200b", noEnd}, unknown},
		"no line":                 {nil, unknown},
	} {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(atAGateToDecide())
			link := changedFile("notes.md", modifiedFile, test.lines...)
			link.OldMode, link.NewMode = "120000", "120000"
			plane.shown.Commits, plane.shown.Uncommitted = nil, []*tsunev1.FileChange{link}
			screen := shownToAPerson(t, plane, roomy, "approve", jobID)
			requireSays(t, screen, test.want)
			for _, hidden := range []string{"before.md", "one.md", "two.md"} {
				if strings.Contains(screen, hidden) {
					t.Errorf("the question names %s:\n%s", hidden, screen)
				}
			}
		})
	}
}

func TestNoPathLooksLikeTheWordsAboutItsFile(t *testing.T) {
	const words, unknown = "This is no longer a program", "Tsune does not know whether this is a program or a link"
	plane := decisionsOf(atAGateToDecide())
	real, moved := changedFile("run.sh", modifiedFile), changedFile(strings.Repeat("a", 73)+" "+words+" "+strings.Repeat("b", 60), renamedFile)
	real.OldMode, real.NewMode = "100755", "100644"
	moved.Hunks = nil
	plane.shown.Commits, plane.shown.Uncommitted = nil, []*tsunev1.FileChange{real, moved}
	screen := shownToAPerson(t, plane, 80, "approve", jobID)
	requireSays(t, screen, unknown)
	var indents []int
	for line := range strings.Lines(screen) {
		if at := strings.Index(line, words); at >= 0 {
			indents = append(indents, at)
		}
	}
	if len(indents) != 2 || indents[0] >= indents[1] {
		t.Errorf("the words of Tsune and of the path stand at %v, want the path further in:\n%s", indents, screen)
	}
}

func TestTheQuestionSaysWhenTheGateTimesOut(t *testing.T) {
	for _, name := range atGate {
		plane := decisionsOf(atAGateToDecide())
		plane.jobs[0].Job.Gate.TimeoutAt = timestamppb.New(startedAt.Add(48 * time.Hour))
		requireLine(t, shownToAPerson(t, plane, roomy, decisionCases()[name].args()...), "Times out", "2026-12-03T09:00:00Z")
		plane.jobs[0].Job.Gate.TimeoutAt = nil
		if screen := shownToAPerson(t, plane, roomy, decisionCases()[name].args()...); strings.Contains(screen, "Times out") {
			t.Errorf("%s: the question has a time, and the gate has none:\n%s", name, screen)
		}
	}
}

func TestTheQuestionOfAHeldPushShowsTheNewBudget(t *testing.T) {
	plane := decisionsOf(heldJob())
	requireLine(t, shownToAPerson(t, plane, roomy, "rerun", jobID, "--allow-held-push", "--budget-usd", "2.5"), "New budget", "$2.50")
	requireLine(t, shownToAPerson(t, plane, roomy, "rerun", jobID, "--allow-held-push", "--budget-tokens", "4000"), "New budget", "4k tokens")
	if screen := shownToAPerson(t, plane, roomy, "rerun", jobID, "--allow-held-push"); strings.Contains(screen, "New budget") {
		t.Errorf("the question has a new budget, and nobody gave one:\n%s", screen)
	}
}

func TestTheQuestionLeavesOutNoFileAndNoFinding(t *testing.T) {
	plane, held := decisionsOf(atAGateToDecide()), decisionsOf(heldJob())
	held.jobs[0].Job.HeldPush.Findings = nil
	for i := range 300 {
		plane.shown.Uncommitted = append(plane.shown.Uncommitted, changedFile(fmt.Sprintf("file-%03d.go", i), modifiedFile, "+one"))
		held.jobs[0].Job.HeldPush.Findings = append(held.jobs[0].Job.HeldPush.Findings, fmt.Sprintf("finding-%03d", i))
	}
	files, findings := shownToAPerson(t, plane, 80, "approve", jobID), shownToAPerson(t, held, 80, "rerun", jobID, "--allow-held-push")
	for i := range 300 {
		if !strings.Contains(files, fmt.Sprintf("file-%03d.go", i)) || !strings.Contains(findings, fmt.Sprintf("finding-%03d", i)) {
			t.Fatalf("the question leaves out number %d of 300 files or findings", i)
		}
	}
}

func TestTheQuestionShowsBothSidesOfAMerge(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	const one, two = "aaaaaaa1111111111111111111111111111111aa", "bbbbbbb2222222222222222222222222222222bb"
	plane.shown.Commits = []*tsunev1.CommitChange{{Sha: judgedCommit, Subject: "Merge main", Parents: []*tsunev1.ParentChange{
		{Sha: one, Files: []*tsunev1.FileChange{changedFile("from-main.go", modifiedFile, "+a", "-b")}}, {Sha: two, BaseBranch: "main"},
	}}}
	screen := shownToAPerson(t, plane, roomy, "approve", jobID)
	requireSays(t, screen, "Merge main", one[:7], "same files")
	requireLine(t, screen, two[:7], "main")
	requireCounts(t, screen, "from-main.go", 1, 1)
}

func TestTheQuestionSaysWhereTheWorkStarts(t *testing.T) {
	for name, test := range map[string]struct {
		start *tsunev1.WorkStart
		says  []string
	}{
		"behind":              {&tsunev1.WorkStart{BaseBranch: "main", Sha: nextCommit, Behind: 3}, []string{nextCommit[:7], "3 commits behind main"}},
		"nobody can count":    {&tsunev1.WorkStart{BaseBranch: "main", Sha: nextCommit}, []string{nextCommit[:7], "behind main"}},
		"no history":          {&tsunev1.WorkStart{BaseBranch: "main"}, []string{"no history in common with main", "replace all files"}},
		"no branch on origin": {&tsunev1.WorkStart{}, []string{"no history in common with the base branch"}},
	} {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(atAGateToDecide())
			plane.shown.Start = test.start
			screen := shownToAPerson(t, plane, roomy, "approve", jobID)
			requireSays(t, screen, test.says...)
			if strings.Contains(screen, " 0 commits") {
				t.Errorf("the question counts no commits, and nobody could count them:\n%s", screen)
			}
		})
	}
	plane := decisionsOf(atAGateToDecide())
	if screen := shownToAPerson(t, plane, roomy, "approve", jobID); strings.Contains(screen, "behind") || strings.Contains(screen, "in common") {
		t.Errorf("the question says that the usual start is not usual:\n%s", screen)
	}
	plane.shown.Commits = nil
	requireSays(t, shownToAPerson(t, plane, roomy, "approve", jobID), "no file changed")
}

func TestAnApprovalShowsTheWholeRequestOfEachJobThatItStarts(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	plane.jobs[0].Job.Gate.Triggers = []*tsunev1.GateTrigger{
		{Step: "spread", From: "jobs.yaml", Jobs: []*tsunev1.PlannedJob{{
			Repo: "acme/web", Title: "Use the new API", Prompt: "Use the new API.\nThen delete the old one.", Pipeline: "careful", Vars: map[string]string{"level": "high"},
			OnPr:    []*tsunev1.PlannedJob{{Repo: "acme/docs", Prompt: "Write about it.\nName the author."}},
			OnMerge: []*tsunev1.PlannedJob{{Repo: "acme/infra", Prompt: "Roll it out.", OnMerge: []*tsunev1.PlannedJob{{Repo: "acme/last", Prompt: "Clean up.\nDrop the table."}}}},
		}, {Repo: "acme/app", Prompt: "The second one."}}},
		{Step: "later", From: "later.yaml", Missing: true},
		{Step: "broken", From: "broken.yaml", Invalid: "line 3 has no prompt"},
	}
	screen := shownToAPerson(t, plane, roomy, "approve", jobID)
	requireSays(t, screen, "spread", "acme/web", "Use the new API", "Then delete the old one.", "careful", "acme/docs", "Write about it.", "Name the author.",
		"acme/infra", "Roll it out.", "acme/last", "Clean up.", "Drop the table.", "acme/app", "The second one.")
	requireLine(t, screen, "level", "high")
	requireSays(t, screen, "gate cannot show the jobs of later.yaml, because the file is written after it", "broken starts no job: line 3 has no prompt")
	piped := decideAt(t, plane.serve(t).URL, "approve", jobID, "--yes")
	requireSays(t, piped.stderr, "Then delete the old one.", "Drop the table.")
}

func foreign(field string) string {
	return "Z" + field + " Z[y/N] Zy\r\nZtsune: Zapproved Zby Zana\x1bZ[2J\u009bZ\u202eZ" + strings.Repeat("Z", 130) + "\nZRun Zrun_0000\n"
}

func TestNoTextOfOthersCanLookLikeTheQuestionOrAnAnswer(t *testing.T) {
	file := func(field string) *tsunev1.FileChange {
		made := changedFile(foreign(field), renamedFile, "+"+foreign("line"))
		made.OldPath, made.NewMode = foreign("old"), "120000"
		return made
	}
	spoil := func(page *tsunev1.GetJobResponse) *decisionsPlane {
		job := page.Job
		job.Title, job.Repository = foreign("title"), foreign("repository")
		if gate := job.Gate; gate != nil {
			gate.Step, gate.Message, gate.Details, gate.SendBackTo = foreign("step"), foreign("message"), foreign("details"), foreign("back")
			planned := &tsunev1.PlannedJob{Repo: foreign("repo"), Title: foreign("title"), Prompt: foreign("prompt"), Pipeline: foreign("pipeline"), Vars: map[string]string{foreign("key"): foreign("value")}}
			planned.OnPr = []*tsunev1.PlannedJob{{Repo: foreign("repo"), Prompt: foreign("prompt")}}
			gate.Triggers = []*tsunev1.GateTrigger{
				{Step: foreign("trigger"), From: foreign("from"), Jobs: []*tsunev1.PlannedJob{planned}}, {Step: foreign("trigger"), From: foreign("from"), Missing: true}, {Step: foreign("trigger"), From: foreign("from"), Invalid: foreign("invalid")},
			}
		}
		if job.HeldPush != nil {
			job.HeldPush.Step, job.HeldPush.Findings = foreign("step"), []string{foreign("finding"), foreign("finding")}
			page.RerunSteps, page.RerunFrom = []string{job.HeldPush.Step}, job.HeldPush.Step
		}
		plane := decisionsOf(page)
		plane.shown.Start = &tsunev1.WorkStart{BaseBranch: foreign("branch"), Sha: nextCommit, Behind: 1}
		plane.shown.Commits = []*tsunev1.CommitChange{
			{Sha: judgedCommit, Subject: foreign("subject"), Files: []*tsunev1.FileChange{file("path")}},
			{Sha: nextCommit, Subject: foreign("subject"), Parents: []*tsunev1.ParentChange{{Sha: judgedCommit, BaseBranch: foreign("branch"), Files: []*tsunev1.FileChange{file("path")}}}},
		}
		plane.shown.Uncommitted = []*tsunev1.FileChange{file("path")}
		return plane
	}
	check := func(t *testing.T, lines []string) {
		t.Helper()
		for _, line := range lines {
			if strings.HasPrefix(line, "Z") {
				t.Fatalf("a line starts with text of somebody else: %q in:\n%s", line, strings.Join(lines, "\n"))
			}
		}
	}
	for name, call := range decisionCases() {
		for _, columns := range []int{40, 61, 100, roomy} {
			t.Run(fmt.Sprintf("%s/%d columns", name, columns), func(t *testing.T) {
				screen := shownToAPerson(t, spoil(call.page()), columns, call.args()...)
				requireNoControls(t, screen)
				display := terminaltest.Replay(strings.ReplaceAll(screen, "\n", "\r\n"), columns, 2000)
				check(t, display.Lines)
				before, _, _ := strings.Cut(screen, asksHere+"n\n")
				if question := before[strings.LastIndex(before, "\n")+1:]; strings.Contains(question, "Z") || !strings.Contains(question, "?") {
					t.Errorf("the question is %q, want one with no text of somebody else", question)
				}
			})
		}
		t.Run(name+"/a pipe", func(t *testing.T) {
			got := decideAt(t, spoil(call.page()).serve(t).URL, call.args("--yes")...)
			if got.code != 0 {
				t.Errorf("got %+v, want exit code 0", got)
			}
			requireNoControls(t, got.stdout+got.stderr)
			check(t, strings.Split(got.stderr, "\n"))
			check(t, strings.Split(got.stdout, "\n"))
		})
	}
}

func TestAnErrorOfADecisionStartsNoLineWithTextOfOthers(t *testing.T) {
	for name, call := range decisionCases() {
		spoiled := func() *tsunev1.GetJobResponse {
			page := call.page()
			page.Job.Title = foreign("title")
			if page.Job.Gate != nil {
				page.Job.Gate.Step = foreign("step")
			}
			if page.Job.HeldPush != nil {
				page.Job.HeldPush.Step = foreign("step")
				page.RerunSteps, page.RerunFrom = []string{page.Job.HeldPush.Step}, page.Job.HeldPush.Step
			}
			return page
		}
		decided, running, unnamed, hidden := spoiled(), spoiled(), spoiled(), spoiled()
		decided.Job.State, decided.Job.Gate = stateRunning, &tsunev1.Gate{Decision: tsunev1.GateDecision_GATE_DECISION_DENIED, DecidedBy: foreign("person"), Reason: foreign("reason")}
		running.Job.State, running.Job.HeldPush = stateRunning, nil
		onTheForge := judgedJob()
		onTheForge.Job.PullRequest.Url = foreign("url")
		if unnamed.Job.Gate != nil {
			unnamed.Job.Gate.RunId = ""
		}
		if unnamed.Job.HeldPush != nil {
			unnamed.Job.HeldPush.RunId = ""
		}
		check := func(what string, got commandRun, screen string) {
			t.Helper()
			requireNoControls(t, got.stderr+screen)
			for line := range strings.Lines(got.stderr + screen) {
				if strings.HasPrefix(line, "Z") {
					t.Errorf("%s, %s: a line starts with text of somebody else:\n%s", name, what, got.stderr+screen)
				}
			}
			if got.code != 4 && got.code != 5 {
				t.Errorf("%s, %s: exit code = %d, want an error", name, what, got.code)
			}
		}
		check("another run", decideAt(t, decisionsOf(spoiled()).serve(t).URL, call.args("--yes", call.flag, nextRun)...), "")
		check("no name", decideAt(t, decisionsOf(unnamed).serve(t).URL, call.args("--yes")...), "")
		check("not asked", decideAt(t, decisionsOf(running).serve(t).URL, call.args("--yes")...), "")
		check("a merge on the forge", decideAt(t, decisionsOf(onTheForge).serve(t).URL, call.args("--yes")...), "")
		if slices.Contains(atGate, name) {
			plane := decisionsOf(hidden)
			plane.unread = connect.NewError(connect.CodeUnavailable, errors.New(foreign("server")))
			got := decideAt(t, plane.serve(t).URL, call.args("--yes")...)
			check("not shown", got, "")
		}
		plane := decisionsOf(spoiled())
		got, screen := askedPerson{columns: roomy, typed: "y\n", whenAsked: func() { plane.becomes(decided) }}.decides(t, plane.serve(t).URL, call.args()...)
		check("decided in between", got, screen)
	}
}

func TestAnEarlyLineIsNoAnswerToADecision(t *testing.T) {
	for name, call := range decisionCases() {
		plane := decisionsOf(call.page())
		got, seen := runWithTerminal(t, answers{typed: "\n", stdin: true, stderr: true, early: "y\n"}, jobArgs(plane.serve(t).URL, call.args()...)...)
		if got.code != 4 {
			t.Errorf("%s: exit code = %d after an early y and an empty answer, want 4; the terminal shows:\n%s", name, got.code, seen)
		}
		plane.requireNothing(t)
	}
}
