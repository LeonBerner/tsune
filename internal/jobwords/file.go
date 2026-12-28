package jobwords

import (
	"strings"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const (
	program   = "a program"
	link      = "a link"
	submodule = "a submodule"
)

var fileTypes = map[string]string{"100755": program, "120000": link, "160000": submodule}

// FileType says that a changed file is, becomes or no longer is a program, a link or a submodule. It is empty for an
// ordinary file, for a program that stays one, and when the server gives no mode. Git gives no mode for a file that only
// moved.
func FileType(file *tsunev1.FileChange) string {
	before, after := fileTypes[file.GetOldMode()], fileTypes[file.GetNewMode()]
	switch {
	case onlyMoved(file) && file.GetOldMode()+file.GetNewMode() == "":
		return "Tsune does not know whether this is a program or a link"
	case file.GetNewMode() == "" && before != "":
		return "This was " + before
	case after == "" && before != "":
		return "This is no longer " + before
	case after == "" || after == program && before == program:
		return ""
	case file.GetOldMode() != "" && after != before:
		return "This is now " + after
	}
	return "This is " + after
}

func onlyMoved(file *tsunev1.FileChange) bool {
	return file.GetKind() == tsunev1.FileChangeKind_FILE_CHANGE_KIND_RENAMED && len(file.GetHunks()) == 0 && !file.GetBinary()
}

func IsLink(file *tsunev1.FileChange) bool { return fileTypes[file.GetNewMode()] == link }

func IsSubmodule(file *tsunev1.FileChange) bool {
	return fileTypes[file.GetOldMode()] == submodule || fileTypes[file.GetNewMode()] == submodule
}

// LinkTarget is a text of others, so filter it for the output. It is empty when the change does not show the whole target
// as one line, or when the target ends with a line break.
func LinkTarget(file *tsunev1.FileChange) string {
	target, lines, whole := "", 0, false
	for _, hunk := range file.GetHunks() {
		isNew := false
		for _, line := range hunk.GetLines() {
			if isNew && strings.HasPrefix(line, `\`) {
				whole = true
			}
			if isNew = strings.HasPrefix(line, "+") || strings.HasPrefix(line, " "); isNew {
				target, lines = line[1:], lines+1
			}
		}
	}
	if lines != 1 || !whole {
		return ""
	}
	return target
}
