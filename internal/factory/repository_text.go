package factory

import (
	"errors"
	"fmt"

	"github.com/LeonBerner/tsune/internal/platform/markdown"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func ofRepository(file string) string { return markdown.Code(".tsune/" + file) }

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
