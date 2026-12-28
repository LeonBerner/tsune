package tui

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	changed = tsunev1.FileChangeKind_FILE_CHANGE_KIND_MODIFIED
	added   = tsunev1.FileChangeKind_FILE_CHANGE_KIND_ADDED
	deleted = tsunev1.FileChangeKind_FILE_CHANGE_KIND_DELETED
	renamed = tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED

	shaOne, shaTwo, shaMain = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d", "2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d1a", "6a9f8c5d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
)

func hunk(oldStart, newStart int32, lines ...string) *tsunev1.DiffHunk {
	return &tsunev1.DiffHunk{OldStart: oldStart, NewStart: newStart, Lines: lines}
}

func file(kind tsunev1.FileChangeKind, path string, hunks ...*tsunev1.DiffHunk) *tsunev1.FileChange {
	return &tsunev1.FileChange{Kind: kind, Path: path, Hunks: hunks}
}

func renamedFile(from, to string, hunks ...*tsunev1.DiffHunk) *tsunev1.FileChange {
	one := file(renamed, to, hunks...)
	one.OldPath = from
	return one
}

func binaryFile(kind tsunev1.FileChangeKind, path string) *tsunev1.FileChange {
	one := file(kind, path)
	one.Binary = true
	return one
}

func commit(sha, subject string, files ...*tsunev1.FileChange) *tsunev1.CommitChange {
	return &tsunev1.CommitChange{Sha: sha, Subject: subject, Files: files}
}

func notCommitted(files ...*tsunev1.FileChange) *tsunev1.GetGateChangeResponse {
	return &tsunev1.GetGateChangeResponse{Uncommitted: files}
}

func smallChange() *tsunev1.GetGateChangeResponse {
	return &tsunev1.GetGateChangeResponse{
		Commits: []*tsunev1.CommitChange{
			commit(shaOne, "Load the config once",
				file(changed, "internal/config/config.go", hunk(10, 10, " data, err := read()", "-return err", "+return parse(data)"), hunk(40, 40, " }", "+", "+func parse(data []byte) error {")),
				renamedFile("internal/config/old.go", "internal/config/file.go")),
		},
		Uncommitted: []*tsunev1.FileChange{file(added, "docs/config.md", hunk(0, 1, "+# Config"))},
	}
}

func theGate() *tsunev1.Job {
	return gateJob("j_load", "Load the config", "harbor/api", 0, "Read the change.")
}

func withChange(inbox Inbox, job *tsunev1.Job, change *tsunev1.GetGateChangeResponse) Inbox {
	change = proto.CloneOf(change)
	change.RunId = job.Gate.RunId
	inbox.Change = Change{Job: job.Id, Run: job.Gate.RunId, Read: change}
	return inbox
}

func readsChange(t *testing.T, columns, rows int, change *tsunev1.GetGateChangeResponse, others ...*tsunev1.Job) *person {
	t.Helper()
	inbox := asksAbout(theGate())
	inbox.List = listOf(append([]*tsunev1.Job{theGate()}, others...)...)
	person := sit(t, columns, rows, inbox)
	person.types(t, "enter")
	person.gets(t, withChange(inbox, theGate(), change))
	return person
}

func (p *person) rawLines() []string { return strings.Split(ansi.Strip(view(p.now, p.at)), "\n") }

func (p *person) changeOnly() string {
	lines := p.lines()
	at := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "  The change") })
	if at < 0 {
		return ""
	}
	return strings.TrimRight(strings.Join(lines[at:len(lines)-3], "\n"), "\n")
}

func (p *person) wantChange(t *testing.T, want string) {
	t.Helper()
	if got := p.changeOnly(); got != strings.Trim(want, "\n") {
		t.Errorf("the change is\n%s\nwant\n%s", got, strings.Trim(want, "\n"))
	}
}

func TestTheScreenOfASmallChange(t *testing.T) {
	readsChange(t, 49, 60, smallChange()).wantChange(t, `
  The change   3 files, +4 −1, 1 commit

  Commit 1 of 1   1a2b3c4   2 files, +3 −1
  │ Load the config once

  File 1 of 3   changed   +3 −1
  │ internal/config/config.go
  10   │ data, err := read()
  11 − │ return err
  11 + │ return parse(data)
  ⋯ 28 lines with no change
  40   │ }
  41 + │
  42 + │ func parse(data []byte) error {

  File 2 of 3   renamed
  from │ internal/config/old.go
  to   │ internal/config/file.go
  Tsune does not know whether this is a
  program or a link.
  No line changed.

  Not committed   1 file, +1 −0

  File 3 of 3   new   +1 −0
  │ docs/config.md
  1 + │ # Config

  The change ends here. It does not show line
  ends, authors or the text below a subject.`)
}

func TestTheChangeFollowsTheWholeQuestionInOneScroll(t *testing.T) {
	person := readsChange(t, 80, 16, smallChange())
	person.wantScreen(t, `
  Kit needs you.  1 job waits for your answer            http://127.0.0.1:4711

  │ Load the config
  harbor/api   just now

  Approve?
  │ Read the change.

  tsune job show j_load says more about this job

  The change   3 files, +4 −1, 1 commit

  Commit 1 of 1   1a2b3c4   2 files, +3 −1
  ────────────────────────────────────────────────────────────────────────────
  Lines 1 to 7 of 33
  a approve  d deny  space next  b prev  n file  esc back  ? keys  q quit`)
	seen := map[string]bool{}
	for range 40 {
		for _, line := range person.lines() {
			seen[line] = true
		}
		person.types(t, "down")
	}
	for _, line := range strings.Split(readsChange(t, 80, 200, smallChange()).changeOnly(), "\n") {
		if !seen[line] {
			t.Errorf("a person who scrolls does not see %q", line)
		}
	}
}

func TestEachKindOfFileSaysWhatItIs(t *testing.T) {
	one := hunk(1, 1, "-a", "+b")
	for name, test := range map[string]struct {
		file *tsunev1.FileChange
		want string
	}{
		"changed":                  {file(changed, "a.go", one), "File 1 of 1   changed   +1 −1\n  │ a.go\n  1 − │ a\n  1 + │ b"},
		"new":                      {file(added, "a.go", hunk(0, 1, "+b")), "File 1 of 1   new   +1 −0\n  │ a.go\n  1 + │ b"},
		"deleted":                  {file(deleted, "a.go", hunk(1, 0, "-b")), "File 1 of 1   deleted   +0 −1\n  │ a.go\n  1 − │ b"},
		"renamed":                  {renamedFile("a.go", "b.go", one), "File 1 of 1   renamed   +1 −1\n  from │ a.go\n  to   │ b.go\n  1 − │ a\n  1 + │ b"},
		"a kind of a newer server": {file(99, "a.go", one), "File 1 of 1   changed in a way that this version does not know   +1 −1\n  │ a.go\n  1 − │ a\n  1 + │ b"},
		"an old name that the kind does not explain": {&tsunev1.FileChange{Kind: changed, OldPath: "a.go", Path: "b.go"},
			"File 1 of 1   changed\n  from │ a.go\n  to   │ b.go\n  No line changed. Perhaps the mode of the file changed. The server does not say."},
		"binary":                {binaryFile(changed, "a.png"), "File 1 of 1   changed, binary\n  │ a.png\n  A binary file has no lines to show."},
		"new and binary":        {binaryFile(added, "a.png"), "File 1 of 1   new, binary\n  │ a.png\n  A binary file has no lines to show."},
		"new and empty":         {file(added, "a.go"), "File 1 of 1   new\n  │ a.go\n  The file is empty."},
		"deleted and empty":     {file(deleted, "a.go"), "File 1 of 1   deleted\n  │ a.go\n  The file was empty."},
		"only the mode, or odd": {file(changed, "run.sh"), "File 1 of 1   changed\n  │ run.sh\n  No line changed. Perhaps the mode of the file changed. The server does not say."},
		"perhaps a submodule": {file(changed, "lib", hunk(1, 1, "-Subproject commit "+shaOne, "+Subproject commit "+shaTwo)),
			"File 1 of 1   changed   +1 −1\n  │ lib\n  This is perhaps a submodule. Its files are then not in this change.\n  1 − │ Subproject commit " + shaOne + "\n  1 + │ Subproject commit " + shaTwo},
		"no end of line":         {file(changed, "a", hunk(1, 1, "-a", "+b", `\ No newline at end of file`)), "File 1 of 1   changed   +1 −1\n  │ a\n  1 − │ a\n  1 + │ b\n    \\ │ No newline at end of file"},
		"line ends":              {file(changed, "a", hunk(1, 1, "-a", "-b", "+a", "+b")), "File 1 of 1   changed   +2 −2\n  │ a\n  Some removed and added lines look the same here. Spaces, tabs, the ends of the lines or bytes that are not UTF-8\n  can differ.\n  1 − │ a\n  2 − │ b\n  1 + │ a\n  2 + │ b"},
		"a line that moved":      {file(changed, "a", hunk(1, 1, "-a", " b", "+a")), "File 1 of 1   changed   +1 −1\n  │ a\n  1 − │ a\n  1   │ b\n  2 + │ a"},
		"only the last line end": {file(changed, "a", hunk(1, 1, "-a", `\ No newline at end of file`, "+a")), "File 1 of 1   changed   +1 −1\n  │ a\n  1 − │ a\n    \\ │ No newline at end of file\n  1 + │ a"},
		"an odd mark":            {file(changed, "a", hunk(1, 1, "", "*b")), "File 1 of 1   changed   +0 −0\n  │ a\n  1   │\n    ? │ *b"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := readsChange(t, 120, 60, notCommitted(test.file)).changeOnly(); !strings.Contains(got, "\n\n  "+test.want+"\n\n  The change ends here.") {
				t.Errorf("the change is\n%s\nwant in it\n  %s", got, test.want)
			}
		})
	}
}

func TestAFileSaysThatItIsAProgramOrALink(t *testing.T) {
	word := regexp.MustCompile(`(?i)program|link|does not say`)
	for name, test := range map[string]struct {
		file     *tsunev1.FileChange
		old, new string
		want     string
	}{
		"becomes a program": {file(changed, "run.sh"), "100644", "100755", "program"},
		"a new program":     {file(added, "run.sh", hunk(0, 1, "+a")), "", "100755", "program"},
		"a link":            {file(added, "notes.md", hunk(0, 1, "+docs/guide.md", `\ No newline at end of file`)), "", "120000", "link"},
		"an ordinary file":  {file(changed, "notes.md", hunk(1, 1, "-a", "+b")), "100644", "100644", ""},
	} {
		t.Run(name, func(t *testing.T) {
			test.file.OldMode, test.file.NewMode = test.old, test.new
			got := readsChange(t, 120, 60, notCommitted(test.file)).changeOnly()
			if found := strings.ToLower(word.FindString(got)); found != test.want {
				t.Errorf("the change says %q, want %q:\n%s", found, test.want, got)
			}
		})
	}
}

func TestLinesThatLookTheSameHaveAWarning(t *testing.T) {
	t.Parallel()
	const warning = "Some removed and added lines look the same here. Spaces, tabs, the ends of the lines or bytes that are not UTF-8 can differ."
	const noEnd = `\ No newline at end of file`
	for name, test := range map[string]struct {
		lines []string
		warns bool
	}{
		"a tab and spaces":                          {[]string{"-\tfoo", "+    foo"}, true},
		"a space that is wider":                     {[]string{"-a b", "+a\u00a0b"}, true},
		"a blank of Braille":                        {[]string{"-a b", "+a\u2800b"}, true},
		"bytes that are not UTF-8":                  {[]string{"-a\ufffdb", "+a\ufffdb"}, true},
		"another place in the same block":           {[]string{"-a", "-b", "+b"}, true},
		"a later added line":                        {[]string{"-a", "+b", "+a"}, true},
		"the ends of the lines, and no last end":    {[]string{"-a", "-b", noEnd, "+a", "+b", noEnd}, true},
		"the last of three blocks":                  {[]string{"-a", "+b", " c", "-d", "+e", " f", "-g", "+g"}, true},
		"spaces at the end, which show":             {[]string{"-foo", "+foo  "}, false},
		"only the last end, which has its own row":  {[]string{"-a", noEnd, "+a"}, false},
		"only the last end, which is gone":          {[]string{"-a", "+a", noEnd}, false},
		"a line, and no end below it":               {[]string{"-a", "-b", noEnd, "+a", "+c"}, true},
		"the last line, both with no end":           {[]string{"-a", noEnd, "+a", noEnd}, true},
		"the last line, only one with an end":       {[]string{"-a", "-b", noEnd, "+c", "+b"}, false},
		"an empty line that both sides have":        {[]string{"-one()", "-", "+two()", "+"}, false},
		"a lone bracket that both sides have":       {[]string{"-one()", "-}", "+}", "+two()"}, false},
		"brackets and nothing else":                 {[]string{"-}", "-\t)", "+}", "+    )"}, true},
		"an empty line and nothing else":            {[]string{"-", "+"}, true},
		"brackets in another order":                 {[]string{"-}", "-)", "+)", "+}"}, false},
		"an empty line with blanks":                 {[]string{"-one()", "-  ", "-}\t", "+  ", "+}\t", "+two()"}, false},
		"a wide space beside two spaces":            {[]string{"-Tokyo  Osaka", "+Tokyo\u3000Osaka"}, true},
		"a wide space beside one space":             {[]string{"-Tokyo Osaka", "+Tokyo\u3000Osaka"}, false},
		"a bracket after a tab and after spaces":    {[]string{"-one()", "-\t}", "+    }", "+two()"}, true},
		"signs around an odd space":                 {[]string{"-one()", `-" ",`, "+\"\u00a0\",", "+two()"}, true},
		"a list of signs with a tab":                {[]string{"-one()", "-- '*'", "+-\t'*'", "+two()"}, false},
		"a list of signs with a tab like spaces":    {[]string{"-one()", "--   '*'", "+-\t'*'", "+two()"}, true},
		"only a byte that is not UTF-8":             {[]string{"-one()", "-\ufffd", "+\ufffd", "+two()"}, true},
		"two brackets, and one of them differs":     {[]string{"-one()", "-\t}", "-    }", "+    }", "+two()"}, true},
		"three brackets, and the first one differs": {[]string{"-one()", "-\t}", "-    }", "-    }", "+    }", "+two()"}, true},
		"a bracket with a wide space at its end":    {[]string{"-one()", "-}\u3000", "+}\u3000", "+two()"}, false},
		"a digit":                                   {[]string{"-1", "-b", "+c", "+1"}, true},
		"a sign of another script":                  {[]string{"-設", "-b", "+c", "+設"}, true},
		"a line that moves over another one":        {[]string{"-a", " b", "+a"}, false},
		"other lines":                               {[]string{"-a", "-b", "+c"}, false},
		"only added lines":                          {[]string{"+a", "+a"}, false},
	} {
		got := readsChange(t, 160, 60, notCommitted(file(changed, "a", hunk(1, 1, test.lines...)))).changeOnly()
		if strings.Contains(got, "\n  │ a\n  "+warning+"\n") != test.warns {
			t.Errorf("%s: want the warning: %t\n%s", name, test.warns, got)
		}
	}
	if got := readsChange(t, 160, 60, notCommitted(file(changed, "a", hunk(1, 1, "-a"), hunk(9, 9, "+a")))).changeOnly(); strings.Contains(got, warning) {
		t.Errorf("two parts of a file with the same text have the warning:\n%s", got)
	}
}

func TestAMergeShowsItsChangeAgainstEachParent(t *testing.T) {
	merge := commit(shaTwo, "Merge main")
	merge.Parents = []*tsunev1.ParentChange{
		{Sha: shaOne, Files: []*tsunev1.FileChange{file(changed, "a.go", hunk(1, 1, "+a", "+b")), file(changed, "b.go", hunk(1, 1, "+b"))}},
		{Sha: shaMain, BaseBranch: "main", Files: []*tsunev1.FileChange{file(changed, "own.go", hunk(1, 1, "+own"))}},
	}
	change := &tsunev1.GetGateChangeResponse{Commits: []*tsunev1.CommitChange{commit(shaOne, "Load the config once", file(changed, "own.go", hunk(1, 1, "+own"))), merge}}
	got := readsChange(t, 80, 80, change).changeOnly()
	want := `
  Commit 2 of 2   2b3c4d5   a merge
  │ Merge main
  A merge joins 2 commits. Each list below shows what it changes against one
  of them.

  Against 6a9f8c5   1 file, +1 −0
  branch │ main

  File 2 of 4   changed   +1 −0
  │ own.go
  1 + │ own

  Against 1a2b3c4   2 files, +3 −0
  commit │ Load the config once

  File 3 of 4   changed   +2 −0
`
	if !strings.Contains(got, want) || !strings.HasPrefix(got, "  The change   4 files, +5 −0, 2 commits\n") {
		t.Errorf("the change is\n%s\nwant in it%s", got, want)
	}

	merge.Parents[1].Files = nil
	got = readsChange(t, 120, 80, change).changeOnly()
	if want := "\n  Against 6a9f8c5   no file\n  branch │ main\n  This merge has the same files as 6a9f8c5. It keeps nothing of the other side.\n\n  Against 1a2b3c4"; !strings.Contains(got, want) {
		t.Errorf("the change is\n%s\nwant in it%s", got, want)
	}
	merge.Parents = append(merge.Parents, &tsunev1.ParentChange{Sha: "cccccccccc", Files: []*tsunev1.FileChange{binaryFile(added, "x")}})
	got = readsChange(t, 120, 80, change).changeOnly()
	if !strings.Contains(got, "It keeps nothing of the other sides.") || !strings.Contains(got, "A merge joins 3 commits.") || !strings.Contains(got, "Against ccccccc   1 file\n") {
		t.Errorf("the merge of 3 commits is\n%s", got)
	}
}

func TestTheChangeSaysWhereTheWorkStarts(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		start *tsunev1.WorkStart
		want  string
	}{
		"behind":          {&tsunev1.WorkStart{BaseBranch: "main", Sha: shaMain, Behind: 12}, "\n  This work starts from 6a9f8c5, which is 12 commits behind the base branch.\n  branch │ main\n"},
		"one behind":      {&tsunev1.WorkStart{BaseBranch: "main", Sha: shaMain, Behind: 1}, "which is 1 commit behind the base branch.\n  branch │ main\n"},
		"no count":        {&tsunev1.WorkStart{BaseBranch: "main", Sha: shaMain}, "from 6a9f8c5, which is behind the base branch.\n  branch │ main\n"},
		"no history":      {&tsunev1.WorkStart{BaseBranch: "main"}, "\n  This work has no history in common with the base branch. Its files replace all files of it.\n  branch │ main\n"},
		"no known branch": {&tsunev1.WorkStart{}, "Its files replace all files of it.\n\n"},
	} {
		for _, files := range [][]*tsunev1.FileChange{nil, {file(changed, "a.go", hunk(1, 1, "+a"))}} {
			change := notCommitted(files...)
			change.Start = test.start
			if got := readsChange(t, 120, 60, change).changeOnly(); !strings.Contains(got, test.want) {
				t.Errorf("%s, %d files: the change is\n%s\nwant in it%s", name, len(files), got, test.want)
			}
		}
	}
	if got := readsChange(t, 120, 60, smallChange()).changeOnly(); strings.Contains(got, "This work") {
		t.Errorf("the work starts at the tip, and the change is\n%s", got)
	}
}

func TestAChangeWithNoFileOrNoRepository(t *testing.T) {
	for name, test := range map[string]struct {
		change       *tsunev1.GetGateChangeResponse
		whole, first string
	}{
		"nothing changed": {notCommitted(), "  The change   No file changed\n\n  The change ends here. It does not show line ends, authors or the text below a subject.", "No file changed"},
		"a commit with no file": {&tsunev1.GetGateChangeResponse{Commits: []*tsunev1.CommitChange{commit(shaOne, "Start the build again")}},
			"  The change   No file changed, 1 commit\n\n  Commit 1 of 1   1a2b3c4   no file\n  │ Start the build again\n  This commit changes no file.\n\n  The change ends here. It does not show line ends, authors or the text below a subject.", "No file changed, 1 commit"},
		"no repository": {&tsunev1.GetGateChangeResponse{NoRepository: true}, "  The change   unknown\n  The workspace has no Git repository, so Tsune does not know what changed.", "The change is unknown"},
	} {
		person := readsChange(t, 120, 60, test.change)
		person.wantChange(t, test.whole)
		person.types(t, "esc")
		if !slices.Contains(person.lines(), "  "+test.first) {
			t.Errorf("%s: the first screen does not say %q:\n%s", name, test.first, person.sees())
		}
		if test.change.NoRepository && person.says("No file changed") {
			t.Errorf("no repository looks like no change:\n%s", person.sees())
		}
	}
}

func TestTheFirstScreenOfAGateNamesTheChange(t *testing.T) {
	job := theGate()
	inbox := asksAbout(job)
	wantLine := func(person *person, line string) {
		t.Helper()
		if lines := person.lines(); lines[person.rowsOfTheHead()+10] != "  "+line {
			t.Errorf("line %d of the job is %q, want %q:\n%s", 10, lines[person.rowsOfTheHead()+10], line, person.sees())
		}
	}
	person := sit(t, 49, 30, inbox)
	wantLine(person, "Enter shows the change")
	head := person.lines()[:person.rowsOfTheHead()+10]
	person.types(t, "enter", "esc")
	wantLine(person, "Enter shows the change")
	failed := inbox
	failed.Change = Change{Job: job.Id, Run: job.Gate.RunId, Reason: "no answer"}
	person.gets(t, failed)
	wantLine(person, "Tsune could not read the change")
	person.gets(t, withChange(inbox, job, smallChange()))
	wantLine(person, "3 files, +4 −1, 1 commit")
	if after := person.lines()[:person.rowsOfTheHead()+10]; !slices.Equal(after, head) {
		t.Errorf("the change moves the job:\n%s", person.sees())
	}
	for kind, job := range map[string]*tsunev1.Job{"a pull request": letters("A")[0], "a failure": fiveJobs()[3]} {
		if person := sit(t, 80, 40, inboxOf(job)); strings.Contains(person.sees(), "the change") {
			t.Errorf("%s has a change of a gate:\n%s", kind, person.sees())
		}
	}
}

func TestTheLineOfTheChangeTakesNoLineOfTheReasonAndNoRow(t *testing.T) {
	t.Parallel()
	job := theGate()
	job.Gate.Message = longReason
	plain := proto.CloneOf(job)
	plain.State, plain.Group, plain.HeldPush = tsunev1.JobState_JOB_STATE_FAILED, tsunev1.JobGroup_JOB_GROUP_FAILED, &tsunev1.HeldPush{Findings: []string{longReason}}
	for _, others := range []int{0, 3, 8} {
		with, without := withPage(inboxOf(append([]*tsunev1.Job{job}, manyJobs(others)...)...), asksAbout(job).Page.Read), inboxOf(append([]*tsunev1.Job{plain}, manyJobs(others)...)...)
		for _, columns := range []int{49, 80} {
			for rows := 6; rows <= 40; rows++ {
				gate, push := sit(t, columns, rows, with), sit(t, columns, rows, without)
				push = push.withoutKit()
				gate.requireFit(t, columns, rows)
				if len(gate.rows()) != len(push.rows()) || gate.says(longReason) != push.says(longReason) {
					t.Fatalf("%d by %d, %d others: the line of the change takes the place of the reason or of a row:\n%s", columns, rows, others, gate.sees())
				}
				lines := push.lines()
				if free := len(push.rows()) == others && lines[rows-4] == "" && push.says(longReason); free != gate.says("Enter shows the change") {
					t.Fatalf("%d by %d, %d others: a line is free: %t, and the screen is\n%s", columns, rows, others, free, gate.sees())
				}
			}
		}
	}
}

func TestOnlyTheChangeOfTheQuestionOnTheScreenShows(t *testing.T) {
	job := theGate()
	next := proto.CloneOf(job)
	next.Gate.RunId = "r_2"
	twin := proto.CloneOf(job)
	twin.Id = "j_2"
	noRun := proto.CloneOf(job)
	noRun.Gate.RunId = ""
	person := func(jobs ...*tsunev1.Job) *person {
		person := sit(t, 80, 40, inboxOf(jobs...))
		person.types(t, "enter")
		return person
	}
	ofAnotherRun := withChange(inboxOf(job), job, smallChange())
	ofAnotherRun.Change.Read.RunId = "r_2"
	for name, test := range map[string]struct {
		opened *tsunev1.Job
		gets   Inbox
		says   string
	}{
		"another run in the answer":  {job, ofAnotherRun, "another run"},
		"an answer to the last gate": {next, withChange(inboxOf(next), job, smallChange()), "Tsune reads the change"},
		"another job, the same run":  {twin, withChange(inboxOf(twin), job, smallChange()), "Tsune reads the change"},
		"a gate that names no run":   {noRun, withChange(inboxOf(noRun), noRun, smallChange()), "unknown"},
	} {
		person := person(test.opened)
		person.gets(t, test.gets)
		if person.says("config.go") || person.says("3 files") || !person.says(test.says) {
			t.Errorf("%s: want no change, and %q:\n%s", name, test.says, person.sees())
		}
	}

	if askedJob, askedRun := person(noRun).now.changeToRead(); askedJob != "" || askedRun != "" {
		t.Errorf("the server reads the change of %q and %q, and it can never show", askedJob, askedRun)
	}

	reads := person(job)
	reads.gets(t, withChange(inboxOf(job), job, smallChange()))
	before := reads.changeOnly()
	reads.gets(t, withChange(inboxOf(next), next, notCommitted(file(added, "second.go"))))
	reads.wantNotice(t, asksNew)
	if reads.changeOnly() != before {
		t.Errorf("the change of the next question stands under the old one:\n%s", reads.sees())
	}
	reads.types(t, "x")
	if reads.says("3 files") || reads.says("second.go") {
		t.Errorf("before the person asks for it, the next question has a change:\n%s", reads.sees())
	}
	reads.types(t, "enter")
	reads.gets(t, withChange(inboxOf(next), next, notCommitted(file(added, "second.go"))))
	if !reads.says("second.go") || reads.says("config.go") {
		t.Errorf("the next question does not have its own change:\n%s", reads.sees())
	}
	left := person(job)
	left.gets(t, withChange(inboxOf(job), job, smallChange()), inboxOf())
	left.wantNotice(t, answered)
	if left.changeOnly() != before {
		t.Errorf("after the job left, the change is\n%s", left.sees())
	}
}

func TestAChangeThatCannotBeReadSaysWhy(t *testing.T) {
	job := theGate()
	failed := inboxOf(job)
	failed.Change = Change{Job: job.Id, Run: job.Gate.RunId, Reason: "the database does not answer"}
	person := sit(t, 80, 40, inboxOf(job))
	person.types(t, "enter")
	person.wantChange(t, "  The change\n  Tsune reads the change.")
	person.gets(t, failed)
	person.wantChange(t, "  The change\n  Tsune could not read the change: the database does not answer\n  Tsune tries again")
	failed.Change.Ended = true
	person.gets(t, failed)
	person.wantChange(t, "  The change\n  Tsune could not read the change: the database does not answer")
	failed.Change.Reason = strings.Repeat("It tried again. ", 400)
	person.gets(t, failed)
	person.requireFit(t, 80, 40)

	lost := lostInbox(inboxOf(job))
	person.gets(t, lost)
	person.wantChange(t, "  The change\n  Tsune reads the change when the connection is back.")
	lost.Ended = true
	person.gets(t, lost)
	if person.says("Tsune reads the change") || !person.says("Tsune did not read the change, because the connection ended.") {
		t.Errorf("after the end the screen promises the change:\n%s", person.sees())
	}
	person = readsChange(t, 80, 40, smallChange())
	before := person.changeOnly()
	person.gets(t, lostInbox(inboxOf(job)))
	if person.changeOnly() != before {
		t.Errorf("a lost connection takes the change away:\n%s", person.sees())
	}
}

var lineOfAFile = regexp.MustCompile(`^  (?:( *[0-9]+| +) )?([+−\\? ]) ([│┆]) (.*)$`)

type shownLine struct{ number, sign, text string }

func (p *person) linesOfFiles(t *testing.T) (shown []shownLine) {
	t.Helper()
	for _, line := range p.rawLines() {
		found := lineOfAFile.FindStringSubmatch(line)
		if found == nil {
			continue
		}
		number, sign, bar, text := strings.TrimSpace(found[1]), found[2], found[3], found[4]
		if bar == "│" {
			shown = append(shown, shownLine{number, sign, text})
			continue
		}
		if len(shown) == 0 || number != "" || sign != shown[len(shown)-1].sign {
			t.Fatalf("the row %q goes on with no line before it, or with another sign", line)
		}
		shown[len(shown)-1].text += text
	}
	return shown
}

func withStops(text string) string {
	var spaced strings.Builder
	columns := 0
	for _, r := range text {
		if r == '\t' {
			spaces := 4 - columns%4
			spaced.WriteString(strings.Repeat(" ", spaces))
			columns += spaces
			continue
		}
		spaced.WriteRune(r)
		columns += termtext.Width(string(r))
	}
	return spaced.String()
}

var oddTexts = []string{
	"", " ", "\treturn err", "x\ty\tz", "    indented  ", strings.Repeat("0123456789", 23), "ファイル設定を一度だけ読み込む。ファイル設定を一度だけ読み込む。そして終わり", "e\u0301\u0302 " + strings.Repeat("a\u0301", 60), strings.Repeat("\u0301", 90),
	"a\u202eb\u2066c", "zero\u200bwidth\ufeff", "👩\u200d💻 ⚠\ufe0f", "\x1b[31mred\x1b[2J", "漢\t字\tend", "end \t ", "字  ", "  File 1 of 1   changed", "The change ends here.", "│ not a bar", "- 1 − │ minus", "+++ b/x", "--- a/x", "@@ -1 +1 @@", "cr\rcr", "a\nb",
}

func TestEachLineOfTheChangeIsThereWithItsNumberAndSign(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(9, 919))
	for range 40 {
		var files []*tsunev1.FileChange
		var want []shownLine
		for range 1 + random.IntN(4) {
			one := file(changed, "a.go")
			before, after := int32(1+random.IntN(2000)), int32(1+random.IntN(2000))
			for range 1 + random.IntN(3) {
				before, after = before+int32(random.IntN(50)), after+int32(random.IntN(50))
				part := hunk(before, after)
				for range 1 + random.IntN(12) {
					text := oddTexts[random.IntN(len(oddTexts))]
					visible := func(text string) string {
						text = strings.NewReplacer("\ufe0f", `\ufe0f`, "\n", `\n`).Replace(termtext.VisibleControls(text))
						return withStops(text)
					}
					clean, whole := visible(text), strings.TrimRight(text, " \t")
					withEnd := visible(whole) + strings.NewReplacer(" ", `\x20`, "\t", `\t`).Replace(text[len(whole):])
					switch random.IntN(3) {
					case 0:
						part.Lines = append(part.Lines, "+"+text)
						want = append(want, shownLine{strconv.Itoa(int(after)), "+", withEnd})
						after++
					case 1:
						part.Lines = append(part.Lines, "-"+text)
						want = append(want, shownLine{strconv.Itoa(int(before)), "−", withEnd})
						before++
					case 2:
						part.Lines = append(part.Lines, " "+text)
						want = append(want, shownLine{strconv.Itoa(int(after)), " ", clean})
						before, after = before+1, after+1
					}
				}
				one.Hunks = append(one.Hunks, part)
			}
			files = append(files, one)
		}
		for _, columns := range []int{20, 24, 33, 49, 80, 120} {
			person := readsChange(t, columns, 4000, notCommitted(files...))
			person.requireFit(t, columns, 4000)
			got := person.linesOfFiles(t)
			for i := range max(len(got), len(want)) {
				if i >= len(got) || i >= len(want) {
					t.Fatalf("%d columns: the change shows %d lines, want %d", columns, len(got), len(want))
				}
				one := want[i]
				if columns < 40 {
					one.number = ""
				}
				if got[i] != one {
					t.Fatalf("%d columns: line %d is %+q, want %+q", columns, i, got[i], one)
				}
			}
		}
	}
}

func TestAWindowThatIsTooNarrowForACharacterKeepsIt(t *testing.T) {
	const text = "設定 x"
	for _, betweenWords := range []bool{false, true} {
		if breaks := breaksOf(text, 1, betweenWords); !slices.Equal(breaks, []int{3, 6, 7}) {
			t.Errorf("the rows start at %v, want each character in its own row", breaks)
		}
	}
}

func TestNoTextOfAChangeLooksLikeTheInterface(t *testing.T) {
	t.Parallel()
	const word = "Zebra"
	for name, text := range map[string]string{
		"a heading of a file": "  File 2 of 9   new   +1 −0 " + word, "the end": "\n\n  The change ends here. " + word, "a heading after a line": "x\n  File 2 of 9   new " + word, "a carriage return": "x\r  The change   No file changed " + word,
		"a separator": "\u2028  The change ends here. " + word + "\u2029", "many spaces": strings.Repeat(" ", 200) + "File 2 of 9 " + word, "sequences": "\x1b[2J\x1b[H\x1b]0;" + word + "\x07 \x9b31m " + word,
		"the order of the text": "\u202e" + word + "\u2066 " + word + "\u200f", "zero width": word + "\u200b\u200d\ufeff\ufe0f\U000e0041" + word, "tabs": "\t\tFile 2 of 9\t" + word, "no UTF-8": word + "\xff\xfe" + word,
		"a number and a sign": "12 + │ " + word, "a long name": strings.Repeat("folder/", 40) + word, "wide": strings.Repeat("設定", 60) + word, "accents": word + strings.Repeat("\u0301", 400) + word,
	} {
		t.Run(name, func(t *testing.T) {
			merge := commit(text, text)
			merge.Parents = []*tsunev1.ParentChange{{Sha: shaOne}, {Sha: text, BaseBranch: text, Files: []*tsunev1.FileChange{binaryFile(added, text)}}}
			change := &tsunev1.GetGateChangeResponse{
				Start:       &tsunev1.WorkStart{BaseBranch: text, Sha: shaMain, Behind: 2},
				Commits:     []*tsunev1.CommitChange{commit(shaOne, text, renamedFile(text, text, hunk(1, 1, "-"+text, "+"+text, " "+text, text, `\`+text)), file(added, text)), merge},
				Uncommitted: []*tsunev1.FileChange{file(changed, text), file(deleted, text, hunk(1, 0, "-"+text))},
			}
			own := func(person *person) (lines []string) {
				for _, line := range strings.Split(person.changeOnly(), "\n") {
					if at := strings.IndexAny(line, "│┆"); at >= 0 {
						line = strings.TrimSpace(line[:at])
						if line == "" || !regexp.MustCompile(`^(from|to|branch|commit|[0-9]*? ?[+−\\?]|[0-9]+)$`).MatchString(line) {
							continue
						}
						line = "beside a bar"
					}
					lines = append(lines, line)
				}
				return slices.Compact(lines)
			}
			plain := proto.CloneOf(change)
			for _, one := range []*string{&plain.Start.BaseBranch, &plain.Commits[0].Subject, &plain.Commits[1].Subject, &plain.Commits[1].Parents[1].BaseBranch, &plain.Commits[1].Parents[1].Files[0].Path,
				&plain.Commits[0].Files[0].Path, &plain.Commits[0].Files[0].OldPath, &plain.Commits[0].Files[1].Path, &plain.Uncommitted[0].Path, &plain.Uncommitted[1].Path} {
				*one = "x"
			}
			plain.Uncommitted[1].Hunks[0].Lines[0] = "-x"
			first := plain.Commits[0].Files[0].Hunks[0]
			first.Lines[0], first.Lines[1], first.Lines[2], first.Lines[4] = "-x", "+x", " x", `\x`
			for _, columns := range []int{20, 49, 80} {
				person, without := readsChange(t, columns, 3000, change), readsChange(t, columns, 3000, plain)
				person.requireFit(t, columns, 3000)
				for _, line := range person.lines() {
					before, _, _ := strings.Cut(line, word)
					if before != line && !strings.ContainsAny(before, "│┆") {
						t.Fatalf("%d columns: the row %q has no bar before the text", columns, line)
					}
				}
				if got, want := own(person), own(without); columns == 80 && len(got) != len(want) {
					t.Errorf("the lines of Tsune are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
				raw := styles.ReplaceAllString(view(person.now, noon), "")
				if hidden := regexp.MustCompile(`[\p{Cf}\p{Zl}\p{Zp}\x00-\x09\x0b-\x1f\x7f-\x9f\x{fe00}-\x{fe0f}]`).FindString(raw); hidden != "" {
					t.Errorf("%d columns: the screen has the hidden sign %+q", columns, hidden)
				}
			}
		})
	}
}

func TestANameShowsTheSpacesAndTabsThatNobodySees(t *testing.T) {
	for path, want := range map[string]string{"a.go ": `a.go\x20`, "  a.go": `\x20\x20a.go`, "a\tb": `a\tb`, "a b.go": "a b.go", " ": `\x20`, "": "No name", "a\u00adb": `a\u00adb`,
		"a\u00a0b": `a\u00a0b`, "a\u2800b": `a\u2800b`, "a\u3000": `a\u3000`, "⚠\ufe0f.go": `⚠\ufe0f.go`} {
		if got := readsChange(t, 80, 40, notCommitted(file(added, path))).changeOnly(); !strings.Contains(got, "\n  │ "+want+"\n  The file is empty.") {
			t.Errorf("the name %+q does not show as %s:\n%s", path, want, got)
		}
	}
}

func manyFiles(count, lines int) *tsunev1.GetGateChangeResponse {
	change := notCommitted()
	for i := range count {
		part := hunk(1, 1)
		for line := range lines {
			part.Lines = append(part.Lines, fmt.Sprintf("+line %d of file%03d", line, i))
		}
		change.Uncommitted = append(change.Uncommitted, file(changed, fmt.Sprintf("file%03d.go", i), part))
	}
	return change
}

func (p *person) topOfTheScroll() string {
	lines := p.lines()
	at := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "  Approve?") })
	if at < 0 {
		at = slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "  │ Load the conf") })
	}
	return strings.Join(lines[at+1:len(lines)-3], "\n")
}

func TestTheKeysForTheNextAndThePreviousFile(t *testing.T) {
	for _, size := range [][2]int{{49, 30}, {80, 24}, {30, 12}} {
		person := readsChange(t, size[0], size[1], manyFiles(5, 40))
		start := person.sees()
		if person.types(t, "p"); person.sees() != start {
			t.Errorf("%v: p goes back from the start:\n%s", size, person.sees())
		}
		person.types(t, "n")
		if top := person.topOfTheScroll(); !strings.HasPrefix(top, "\n  The change") || size[1] > 12 && !strings.Contains(person.sees(), "File 1 of 5") {
			t.Fatalf("%v: the first n does not show the start of the change:\n%s", size, person.sees())
		}
		tops := []string{person.sees()}
		for i := 2; i <= 5; i++ {
			person.types(t, "n")
			if top := person.topOfTheScroll(); !strings.HasPrefix(top, fmt.Sprintf("\n  File %d of 5   changed", i)) {
				t.Fatalf("%v: %d times n shows\n%s", size, i, person.sees())
			}
			person.requireFit(t, size[0], size[1])
			tops = append(tops, person.sees())
		}
		if person.types(t, "n"); person.sees() != tops[4] {
			t.Errorf("%v: n goes past the last file:\n%s", size, person.sees())
		}
		person.types(t, "down", "down", "down", "p")
		if person.sees() != tops[4] {
			t.Errorf("%v: p in a file does not go to its start:\n%s", size, person.sees())
		}
		for i := 3; i >= 0; i-- {
			if person.types(t, "p"); person.sees() != tops[i] {
				t.Fatalf("%v: p does not go back to file %d:\n%s", size, i+1, person.sees())
			}
		}
	}
}

func TestTheNextFileSkipsNothingThatStandsBetweenTwoFiles(t *testing.T) {
	long := hunk(1, 1)
	for range 60 {
		long.Lines = append(long.Lines, "+x")
	}
	same := commit(shaTwo, "Undo the work of main")
	same.Parents = []*tsunev1.ParentChange{{Sha: shaOne, Files: []*tsunev1.FileChange{file(changed, "b.go", long)}}, {Sha: shaMain, BaseBranch: "main"}}
	change := &tsunev1.GetGateChangeResponse{Commits: []*tsunev1.CommitChange{commit(shaOne, "First", file(changed, "a.go", long)), commit(shaOne, "Changes no file"), same}}
	person := readsChange(t, 80, 34, change)
	seen := ""
	for range 3 {
		seen += joined(person.sees())
		person.types(t, "n")
	}
	for _, text := range []string{"First", "Changes no file", "This commit changes no file.", "Undo the work of main", "It keeps nothing of the other side."} {
		if !strings.Contains(seen, joined(text)) {
			t.Errorf("a person who goes from file to file does not see %q", text)
		}
	}
}

func TestTheScreenNamesTheKeysAndThePlace(t *testing.T) {
	for _, columns := range []int{49, 60, 80, 120} {
		person := readsChange(t, columns, 24, manyFiles(5, 40))
		person.types(t, "n", "n", "down", "down", "down")
		person.requireFit(t, columns, 24)
		lines := person.lines()
		names := []string{"a approve", "d deny", "esc back", "q quit"}
		if columns >= 60 {
			names = append(names, "space next", "n file")
		}
		for _, name := range names {
			if last := strings.ReplaceAll(lines[23], "n next file", "n file"); !strings.Contains(last, name) {
				t.Errorf("%d columns: the last line is %q, want %s", columns, last, name)
			}
		}
		if place := lines[22]; !regexp.MustCompile(`^  Lines \d+ to \d+ of \d+   File 2 of 5$`).MatchString(place) {
			t.Errorf("%d columns: the place is %q, want the lines and file 2 of 5", columns, place)
		}
		person.types(t, "?")
		if entry := entryOf(person.lines(), regexp.MustCompile(`^  n p `)); !strings.Contains(entry, "file") || !strings.Contains(entry, "next") {
			t.Errorf("%d columns: the help says %q about n and p:\n%s", columns, entry, person.sees())
		}
		if entry := entryOf(person.lines(), regexp.MustCompile(`^  space `)); !strings.Contains(entry, "next page") {
			t.Errorf("%d columns: the help says %q about space:\n%s", columns, entry, person.sees())
		}
	}
	few := readsChange(t, 80, 60, smallChange())
	if last := few.lines()[59]; strings.Contains(last, "file") {
		t.Errorf("all of the change is on the screen, and the last line is %q", last)
	}
	question := readsALongQuestion(t, 80, 24)
	if last := question.lines()[23]; strings.Contains(last, "n next file") || strings.Contains(last, "n file") {
		t.Errorf("a question with no change names the key for a file: %q", last)
	}
}

func TestAPersonWhoComesBackSeesTheChangeAtOnce(t *testing.T) {
	first, second := theGate(), gateJob("j_2", "Another job", "harbor/api", 0, "")
	for name, test := range map[string]struct {
		jobs []*tsunev1.Job
		back []string
	}{
		"one job":  {[]*tsunev1.Job{first}, []string{"esc", "s"}},
		"two jobs": {[]*tsunev1.Job{first, second}, []string{"esc", "1", "1"}},
	} {
		person := sit(t, 80, 40, inboxOf(test.jobs...))
		person.types(t, "enter")
		person.gets(t, withChange(inboxOf(test.jobs...), first, smallChange()))
		before := person.sees()
		person.types(t, test.back...)
		if !person.says("Enter shows the change") {
			t.Errorf("%s: the person is not back at the first screen of the gate:\n%s", name, person.sees())
		}
		if person.types(t, "enter"); person.sees() != before {
			t.Errorf("%s: a person who comes back sees\n%s\nwant\n%s", name, person.sees(), before)
		}
	}
}

func TestAnEmojiInASubjectStaysAsItIs(t *testing.T) {
	got := readsChange(t, 80, 40, &tsunev1.GetGateChangeResponse{Commits: []*tsunev1.CommitChange{commit(shaOne, "♻\ufe0f Refactor a\ufe0f", file(changed, "♻\ufe0f.go", hunk(1, 1, "+♻\ufe0f")))}}).changeOnly()
	for _, want := range []string{"│ ♻\ufe0f Refactor a\\ufe0f\n", "│ ♻\\ufe0f.go\n", "+ │ ♻\\ufe0f\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("the change is\n%s\nwant in it %q", got, want)
		}
	}
}

var fullColors, sixteenColors = tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, tea.ColorProfileMsg{Profile: colorprofile.ANSI}

func TestTheColorsOfAddedAndRemovedLinesNeverStandAlone(t *testing.T) {
	coloredBy := func(profile string, messages ...tea.Msg) string {
		person := readsChange(t, 80, 60, smallChange())
		for _, message := range messages {
			person.gets(t, message)
		}
		if person.changeOnly() != readsChange(t, 80, 60, smallChange()).changeOnly() {
			t.Errorf("%s: the colors change the text", profile)
		}
		return view(person.now, noon)
	}
	seen := map[string]int{}
	for name, test := range map[string]struct {
		messages       []tea.Msg
		green, red     string
		onlyTheSixteen bool
	}{
		"16 colors on dark":  {[]tea.Msg{sixteenColors, onDark}, "\x1b[32m", "\x1b[31m", true},
		"16 colors on light": {[]tea.Msg{sixteenColors, onLight}, "\x1b[32m", "\x1b[31m", true},
		"full, no ground":    {[]tea.Msg{fullColors}, "\x1b[32m", "\x1b[31m", true},
		"full on dark":       {[]tea.Msg{fullColors, onDark}, "\x1b[38;2;126;211;141m", "\x1b[38;2;255;143;136m", false},
		"full on light":      {[]tea.Msg{fullColors, onLight}, "\x1b[38;2;23;107;46m", "\x1b[38;2;179;38;30m", false},
	} {
		raw := coloredBy(name, test.messages...)
		for _, line := range strings.Split(raw, "\n") {
			plain := ansi.Strip(line)
			found := lineOfAFile.FindStringSubmatch(plain)
			sign := ""
			if found != nil {
				sign = found[2]
			}
			seen[sign]++
			if strings.Contains(line, test.green) != (sign == "+") || strings.Contains(line, test.red) != (sign == "−") {
				t.Errorf("%s: the row %q has the sign %q", name, line, sign)
			}
		}
		if test.onlyTheSixteen && strings.Contains(raw, "38;2;") {
			t.Errorf("%s: the screen has other colors than the 16 of the terminal", name)
		}
	}
	if seen["+"] < 15 || seen["−"] < 5 {
		t.Errorf("the rows have the signs %v", seen)
	}
}

func TestALargeChangeScrollsWithoutADelay(t *testing.T) {
	fifty := manyFiles(50, 250)
	oneLine := func(part string) *tsunev1.GetGateChangeResponse {
		return notCommitted(file(changed, "bundle.js", hunk(1, 1, "+"+strings.Repeat(part, 1<<18/len(part)), "+the line after it")))
	}
	for name, change := range map[string]*tsunev1.GetGateChangeResponse{
		"many lines": fifty, "one long line": oneLine("x"), "spaces": oneLine(" "), "accents": oneLine("\u0301"),
		"first letters of Hangul": oneLine("\u1100"), "a long name": notCommitted(file(added, strings.Repeat("folder/", 1<<15))),
		"a long subject": {Commits: []*tsunev1.CommitChange{commit(shaOne, strings.Repeat("word ", 1<<16))}},
	} {
		t.Run(name, func(t *testing.T) {
			person := readsChange(t, 49, 30, change)
			const presses = 60
			least := time.Hour
			for range 3 {
				start := processorTime(t)
				for i := range presses {
					person.types(t, []string{"space", "down", "n", "p", "pgdown", "space"}[i%6])
					_ = view(person.now, noon)
				}
				least = min(least, processorTime(t)-start)
			}
			if each := least / presses; each > 50*time.Millisecond {
				t.Errorf("a key takes %s, want less than 50 ms", each)
			}
			for range 3 {
				person.types(t, "n")
			}
			for range 5 {
				person.types(t, "down")
			}
			person.requireFit(t, 49, 30)
			end := *person
			end.now.readAbove = 1 << 40
			end.gets(t, keyOf("down"))
			if !end.says("The change ends here.") {
				t.Errorf("the end of the scroll is not the end of the change:\n%s", end.sees())
			}
		})
	}
}
