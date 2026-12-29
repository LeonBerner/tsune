// Package strictyaml decodes one YAML document and refuses a key that the target does not have.
package strictyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	unknownField = regexp.MustCompile(`(?s)^line (\d+): field (.*) not found in type`)
	fieldTwice   = regexp.MustCompile(`(?s)^line \d+: field (.*) already set in type`)
	keyTwice     = regexp.MustCompile(`(?s)^line \d+: mapping key (".*") already defined at line`)
	onLine       = regexp.MustCompile(`^(?:yaml: )?line (\d+): `)
	goTypeName   = regexp.MustCompile(`(?s)^(line \d+: cannot unmarshal .*) into ((?:\*|\[\d*\]|map\[[\w.]+\])*)\w+\.\w+$`)
)

var ErrDocuments = errors.New("only one YAML document is allowed")

// Error is what Decode refuses. Its text can quote a value of the file, and its Problems name only keys.
type Error struct {
	Problems []Problem
	err      error
}

func (e *Error) Error() string { return e.err.Error() }
func (e *Error) Unwrap() error { return e.err }

type Problem struct {
	// Line is 0 if the YAML reader names none.
	Line int
	// Key is a key that the target does not have or that the file has twice, and empty for each other problem.
	Key   string
	Twice bool
}

func problemOf(text string) Problem {
	var problem Problem
	if match := onLine.FindStringSubmatch(text); match != nil {
		problem.Line, _ = strconv.Atoi(match[1])
	}
	if match := unknownField.FindStringSubmatch(text); match != nil {
		problem.Key = match[2]
	} else if match := fieldTwice.FindStringSubmatch(text); match != nil {
		problem.Key, problem.Twice = match[1], true
	} else if match := keyTwice.FindStringSubmatch(text); match != nil {
		problem.Key, _ = strconv.Unquote(match[1])
		problem.Twice = true
	}
	return problem
}

func Decode(path string, body []byte, target any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	decoder.KnownFields(true)
	err := decoder.Decode(target)
	if errors.Is(err, io.EOF) {
		return nil
	}
	var typeError *yaml.TypeError
	if errors.As(err, &typeError) {
		problems := make([]string, 0, len(typeError.Errors))
		found := make([]Problem, 0, len(typeError.Errors))
		for _, problem := range typeError.Errors {
			found = append(found, problemOf(problem))
			if match := unknownField.FindStringSubmatch(problem); match != nil {
				problem = fmt.Sprintf("unknown key %s on line %s", match[2], match[1])
			}
			if match := goTypeName.FindStringSubmatch(problem); match != nil {
				problem = match[1]
				if strings.HasPrefix(match[2], "[") {
					problem += " into a list"
				} else if strings.HasPrefix(match[2], "map[") {
					problem += " into a mapping"
				}
			}
			problems = append(problems, problem)
		}
		return &Error{found, fmt.Errorf("parse config %q: %s", path, strings.Join(problems, "; "))}
	}
	if err != nil {
		return &Error{[]Problem{problemOf(err.Error())}, fmt.Errorf("parse config %q: %w", path, err)}
	}
	var extra yaml.Node
	if decoder.Decode(&extra) != io.EOF {
		return &Error{[]Problem{{}}, fmt.Errorf("parse config %q: %w", path, ErrDocuments)}
	}
	return nil
}
