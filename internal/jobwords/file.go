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
// ordinary file, for a program that stays one, and when the server gives no mode.
func FileType(file *tsunev1.FileChange) string {
	before, after := fileTypes[file.GetOldMode()], fileTypes[file.GetNewMode()]
	switch {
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

func IsLink(file *tsunev1.FileChange) bool { return fileTypes[file.GetNewMode()] == link }

func IsSubmodule(file *tsunev1.FileChange) bool {
	return fileTypes[file.GetOldMode()] == submodule || fileTypes[file.GetNewMode()] == submodule
}

// LinkTarget is a text of others, so filter it for the output. It is empty when the change has no lines of the link.
func LinkTarget(file *tsunev1.FileChange) string {
	var target []string
	for _, hunk := range file.GetHunks() {
		for _, line := range hunk.GetLines() {
			if strings.HasPrefix(line, "+") || strings.HasPrefix(line, " ") {
				target = append(target, line[1:])
			}
		}
	}
	return strings.Join(target, "\n")
}
