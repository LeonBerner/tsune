package tui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type lineKind int

const (
	plainLine lineKind = iota
	headingLine
	secondLine
	// quoteLine and fileLine have a text of others, so a bar stands before each of their rows.
	quoteLine
	fileLine
)

type changeLine struct {
	kind  lineKind
	text  string
	label string
	// sign, number and digits belong to a fileLine, and a line with the number 0 has none.
	sign           rune
	number, digits int
	// ascii says that each byte of the text takes one column.
	ascii bool
}

type counts struct{ files, added, removed int }

func countsOf(files []*tsunev1.FileChange) (all counts) {
	for _, file := range files {
		all.files++
		for _, hunk := range file.GetHunks() {
			for _, line := range hunk.GetLines() {
				switch {
				case strings.HasPrefix(line, "+"):
					all.added++
				case strings.HasPrefix(line, "-"):
					all.removed++
				}
			}
		}
	}
	return all
}

func (c counts) plus(other counts) counts {
	return counts{c.files + other.files, c.added + other.added, c.removed + other.removed}
}

func (c counts) lines() string { return fmt.Sprintf("+%d −%d", c.added, c.removed) }

func (c counts) inWords() string {
	switch {
	case c.files == 0:
		return "no file"
	case c.added+c.removed == 0:
		return counted(c.files, "file", "files")
	}
	return counted(c.files, "file", "files") + ", " + c.lines()
}

func countsOfChange(change *tsunev1.GetGateChangeResponse) counts {
	all := countsOf(change.GetUncommitted())
	for _, commit := range change.GetCommits() {
		all = all.plus(countsOf(commit.GetFiles()))
		for _, parent := range commit.GetParents() {
			all = all.plus(countsOf(parent.GetFiles()))
		}
	}
	return all
}

func inOneLine(change *tsunev1.GetGateChangeResponse) string {
	if change.GetNoRepository() {
		return "unknown"
	}
	text := "No file changed"
	if all := countsOfChange(change); all.files > 0 {
		text = all.inWords()
	}
	if commits := len(change.GetCommits()); commits > 0 {
		text += ", " + counted(commits, "commit", "commits")
	}
	return text
}

type changeWriter struct {
	lines []changeLine
	// stops has, for each file, the line after the end of the file before it.
	stops   []int
	fileEnd int
	files   int
}

func linesOfChange(change *tsunev1.GetGateChangeResponse) (lines []changeLine, stops []int) {
	w := &changeWriter{files: countsOfChange(change).files}
	w.gap()
	w.add(headingLine, "The change   "+inOneLine(change))
	if change.GetNoRepository() {
		w.add(plainLine, "The workspace has no Git repository, so Tsune does not know what changed.")
		return w.lines, nil
	}
	w.start(change.GetStart())
	subjects := map[string]string{}
	for i, commit := range change.GetCommits() {
		w.commit(i+1, len(change.GetCommits()), commit, subjects)
		subjects[commit.GetSha()] = commit.GetSubject()
	}
	if files := change.GetUncommitted(); len(files) > 0 {
		w.gap()
		w.add(headingLine, "Not committed   "+countsOf(files).inWords())
		w.filesOf(files)
	}
	w.gap()
	w.add(secondLine, "The change ends here. It does not show file modes, authors or the text below a subject.")
	return w.lines, w.stops
}

func (w *changeWriter) add(kind lineKind, text string) {
	w.lines = append(w.lines, changeLine{kind: kind, text: text, ascii: isPlainASCII(text)})
}

func (w *changeWriter) gap() { w.add(plainLine, "") }

func (w *changeWriter) quote(label, text string) {
	w.lines = append(w.lines, changeLine{kind: quoteLine, label: label, text: text, ascii: isPlainASCII(text)})
}

func (w *changeWriter) start(start *tsunev1.WorkStart) {
	if start == nil {
		return
	}
	w.gap()
	if start.GetSha() == "" {
		w.add(headingLine, "This work has no history in common with the base branch. Its files replace all files of it.")
	} else {
		behind := "behind"
		if start.GetBehind() > 0 {
			behind = counted(int(start.GetBehind()), "commit", "commits") + " behind"
		}
		w.add(headingLine, "This work starts from "+shortSHA(start.GetSha())+", which is "+behind+" the base branch.")
	}
	if start.GetBaseBranch() != "" {
		w.quote("branch", inFull(start.GetBaseBranch()))
	}
}

// shortSHA keeps only hex digits, because it stands in a line of Tsune.
func shortSHA(sha string) string {
	const digits = 7
	head, _ := headOf(sha, digits)
	hex := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'f' {
			return r
		}
		return -1
	}, head)
	return cmp.Or(hex, "unknown")
}

func (w *changeWriter) commit(number, all int, commit *tsunev1.CommitChange, subjects map[string]string) {
	parents := commit.GetParents()
	what := countsOf(commit.GetFiles()).inWords()
	if len(parents) > 0 {
		what = "a merge"
	}
	w.gap()
	w.add(headingLine, fmt.Sprintf("Commit %d of %d   %s   %s", number, all, shortSHA(commit.GetSha()), what))
	w.quote("", cmp.Or(inFull(commit.GetSubject()), "No subject"))
	switch {
	case len(parents) > 0:
		w.add(secondLine, fmt.Sprintf("A merge joins %d commits. Each list below shows what it changes against one of them.", len(parents)))
	case len(commit.GetFiles()) == 0:
		w.add(plainLine, "This commit changes no file.")
	}
	for _, parent := range leastFirst(parents) {
		w.parent(parent, len(parents), subjects)
	}
	w.filesOf(commit.GetFiles())
}

// leastFirst has the order of the web app, because the shortest list says best what a merge did by itself.
func leastFirst(parents []*tsunev1.ParentChange) []*tsunev1.ParentChange {
	return slices.SortedStableFunc(slices.Values(parents), func(one, other *tsunev1.ParentChange) int {
		return cmp.Or(cmp.Compare(len(one.GetFiles()), len(other.GetFiles())), cmp.Compare(linesIn(one.GetFiles()), linesIn(other.GetFiles())))
	})
}

func linesIn(files []*tsunev1.FileChange) (lines int) {
	for _, file := range files {
		for _, hunk := range file.GetHunks() {
			lines += len(hunk.GetLines())
		}
	}
	return lines
}

func (w *changeWriter) parent(parent *tsunev1.ParentChange, parents int, subjects map[string]string) {
	w.gap()
	w.add(headingLine, "Against "+shortSHA(parent.GetSha())+"   "+countsOf(parent.GetFiles()).inWords())
	if parent.GetBaseBranch() != "" {
		w.quote("branch", inFull(parent.GetBaseBranch()))
	}
	if subject := subjects[parent.GetSha()]; subject != "" {
		w.quote("commit", inFull(subject))
	}
	if len(parent.GetFiles()) == 0 {
		others := "side"
		if parents > 2 {
			others = "sides"
		}
		w.add(plainLine, "This merge has the same files as "+shortSHA(parent.GetSha())+". It keeps nothing of the other "+others+".")
	}
	w.filesOf(parent.GetFiles())
}

func (w *changeWriter) filesOf(files []*tsunev1.FileChange) {
	for _, file := range files {
		w.file(file)
	}
}

func (w *changeWriter) file(file *tsunev1.FileChange) {
	w.stops = append(w.stops, w.fileEnd)
	w.gap()
	heading := fmt.Sprintf("File %d of %d   %s", len(w.stops), w.files, wordOf(file.GetKind()))
	if file.GetBinary() {
		heading += ", binary"
	}
	if len(file.GetHunks()) > 0 {
		heading += "   " + countsOf([]*tsunev1.FileChange{file}).lines()
	}
	w.add(headingLine, heading)
	if file.GetOldPath() != "" {
		w.quote("from", nameInFull(file.GetOldPath()))
		w.quote("to", nameInFull(file.GetPath()))
	} else {
		w.quote("", nameInFull(file.GetPath()))
	}
	if why := aboutLines(file); why != "" {
		w.add(plainLine, why)
	}
	w.hunks(file.GetHunks())
	w.fileEnd = len(w.lines)
}

func wordOf(kind tsunev1.FileChangeKind) string {
	switch kind {
	case tsunev1.FileChangeKind_FILE_CHANGE_KIND_MODIFIED:
		return "changed"
	case tsunev1.FileChangeKind_FILE_CHANGE_KIND_ADDED:
		return "new"
	case tsunev1.FileChangeKind_FILE_CHANGE_KIND_DELETED:
		return "deleted"
	case tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED:
		return "renamed"
	}
	return "changed in a way that this version does not know"
}

var submoduleLine = regexp.MustCompile(`^[-+]Subproject commit [0-9a-f]{40,64}(-dirty)?$`)

func aboutLines(file *tsunev1.FileChange) string {
	hunks := file.GetHunks()
	switch {
	case file.GetBinary():
		return "A binary file has no lines to show."
	case len(hunks) == 1 && !slices.ContainsFunc(hunks[0].GetLines(), func(line string) bool { return !submoduleLine.MatchString(line) }):
		return "This is perhaps a submodule. Its files are then not in this change."
	case slices.ContainsFunc(hunks, hidesAChange):
		return "Some removed and added lines look the same. Perhaps the ends of the lines changed. The server does not say."
	case len(hunks) > 0:
		return ""
	case file.GetKind() == tsunev1.FileChangeKind_FILE_CHANGE_KIND_ADDED:
		return "The file is empty."
	case file.GetKind() == tsunev1.FileChangeKind_FILE_CHANGE_KIND_DELETED:
		return "The file was empty."
	case file.GetKind() == tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED:
		return "No line changed."
	}
	return "No line changed. Perhaps the mode of the file changed. The server does not say."
}

// hidesAChange finds an added line that equals the removed one in its place, because the server leaves out a carriage return.
func hidesAChange(hunk *tsunev1.DiffHunk) bool {
	var removed []string
	added := 0
	for _, line := range hunk.GetLines() {
		switch {
		case strings.HasPrefix(line, "-"):
			if added > 0 {
				removed, added = nil, 0
			}
			removed = append(removed, line[1:])
		case strings.HasPrefix(line, "+"):
			if added < len(removed) && removed[added] == line[1:] {
				return true
			}
			added++
		default:
			removed, added = nil, 0
		}
	}
	return false
}

func (w *changeWriter) hunks(hunks []*tsunev1.DiffHunk) {
	first, digits := len(w.lines), 1
	nextUnchanged := 0
	for i, hunk := range hunks {
		before, after := int(hunk.GetOldStart()), int(hunk.GetNewStart())
		if i > 0 {
			between := "⋯"
			if skipped := after - nextUnchanged; skipped > 0 {
				between += " " + counted(skipped, "line", "lines") + " with no change"
			}
			w.add(secondLine, between)
		}
		for _, text := range hunk.GetLines() {
			line := changeLine{kind: fileLine, sign: ' ', text: text}
			switch mark := text[:min(len(text), 1)]; mark {
			case "+":
				line.sign, line.number, line.text = '+', after, text[1:]
				after++
			case "-":
				line.sign, line.number, line.text = '−', before, text[1:]
				before++
			case " ", "":
				line.number, line.text = after, strings.TrimPrefix(text, " ")
				before, after = before+1, after+1
			case `\`:
				line.sign, line.text = '\\', strings.TrimPrefix(text[1:], " ")
			default:
				line.sign = '?'
			}
			line.text = inFull(line.text)
			line.ascii = isPlainASCII(line.text)
			digits = max(digits, len(strconv.Itoa(line.number)))
			w.lines = append(w.lines, line)
		}
		nextUnchanged = after
	}
	for i := range w.lines[first:] {
		w.lines[first+i].digits = digits
	}
}
