package factory

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

const maxShown = 100

// shown is a name that a stranger chose, short and with no character that changes the output around it.
func shown(name string) string {
	count, rest := 0, ""
	for at := range name {
		if count == maxShown {
			name, rest = name[:at], "..."
			break
		}
		count++
	}
	quoted := strconv.Quote(name)
	return quoted[1:len(quoted)-1] + rest
}

func ofRepository(file string) string { return ".tsune/" + shown(file) }

// withoutValues is the text of an error about a file of a repository.
func withoutValues(err error) string {
	if option, ok := errors.AsType[contract.OptionError](err); ok {
		return option.Rule
	}
	if errors.Is(err, errFrontMatter) {
		return "the front matter is not valid YAML, or its name or description is not a text"
	}
	return err.Error()
}

const maxListed = 20

// findings keeps the first ones and counts the others, because a stranger can cause any number of them.
type findings struct {
	first  []string
	others int
}

func (f *findings) add(format string, args ...any) {
	if len(f.first) == maxListed {
		f.others++
		return
	}
	f.first = append(f.first, fmt.Sprintf(format, args...))
}

func (f *findings) lines(noun string) []string {
	if f.others == 0 {
		return f.first
	}
	return append(f.first[:len(f.first):len(f.first)], fmt.Sprintf("and %d more %s", f.others, noun))
}
