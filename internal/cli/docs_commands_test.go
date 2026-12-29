package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

var (
	textBlock     = regexp.MustCompile("(?ms)^ *```text\n.*?^ *```")
	notACommand   = regexp.MustCompile(`"[^"$\n]*(?:\$\w+[^"$\n]*)*"|'[^'\n]*'|(?m:(?:^|\s)#.*$)`)
	inCode        = regexp.MustCompile("(?ms)^ *```.*?^ *```|`[^`]+`")
	commandEnds   = regexp.MustCompile(`\$\(|[|;&()\n]`)
	beforeCommand = regexp.MustCompile("^[`\\s]*(?:(?:\\$|- run:|run:|export|exec|sudo|[A-Z_]+=\\S*) +)*")
	aWord         = regexp.MustCompile(`^[a-z][a-z-]*$`)
	longFlag      = regexp.MustCompile(`^--[a-z][a-z-]*`)
)

func commandsInCode(page string) (commands []string) {
	for _, code := range inCode.FindAllString(textBlock.ReplaceAllString(page, ""), -1) {
		code = notACommand.ReplaceAllString(strings.ReplaceAll(code, "\\\n", " "), " ")
		for _, command := range commandEnds.Split(code, -1) {
			if command = beforeCommand.ReplaceAllString(command, ""); strings.HasPrefix(command, "tsune ") {
				commands = append(commands, strings.Trim(command, "` "))
			}
		}
	}
	return commands
}

func unknownIn(root *cobra.Command, line string) string {
	command, words := root, strings.Fields(line)[1:]
	for len(words) > 0 && aWord.MatchString(words[0]) && command.HasSubCommands() {
		next := slices.IndexFunc(command.Commands(), func(child *cobra.Command) bool { return child.Name() == words[0] })
		if next < 0 {
			return words[0]
		}
		command, words = command.Commands()[next], words[1:]
	}
	command.InitDefaultHelpFlag()
	command.InitDefaultVersionFlag()
	for _, word := range words {
		if word == "--" {
			break
		}
		if flag := longFlag.FindString(word); flag != "" && command.Flag(flag[2:]) == nil {
			return flag
		}
	}
	return ""
}

func TestEachCommandAndFlagInTheDocsExists(t *testing.T) {
	repository := os.DirFS(filepath.Join("..", ".."))
	pages, err := fs.Glob(repository, "*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"docs", "examples", "templates"} {
		if err := fs.WalkDir(repository, folder, func(path string, entry fs.DirEntry, err error) error {
			if path == "docs/adr" {
				return fs.SkipDir
			}
			if strings.HasSuffix(path, ".md") {
				pages = append(pages, path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	root, count := rootForTests(), 0
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, page := range pages {
		body, err := fs.ReadFile(repository, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range commandsInCode(string(body)) {
			count++
			if unknown := unknownIn(root, line); unknown != "" {
				t.Errorf("%s: %q has %s, which tsune does not have", page, line, unknown)
			}
		}
	}
	if count < 500 {
		t.Errorf("found %d commands in the docs, which means the pattern no longer matches them", count)
	}
}
