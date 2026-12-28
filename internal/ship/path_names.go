package ship

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// foldName gives the names that a Mac takes for one file the same text.
func foldName(name string) string { return norm.NFD.String(cases.Fold().String(norm.NFD.String(name))) }

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

// foldedMatches gives the names that match a pattern as a Mac reads them. It leaves out a name and a
// pattern that are both in ASCII, because Git ignores the case of those letters by itself.
func foldedMatches(names, patterns []string) ([]string, error) {
	var found []string
	for _, pattern := range patterns {
		glob := strings.ReplaceAll(strings.TrimSuffix(foldName(pattern), "/"), "[!", "[^")
		// Without a wildcard, a pattern of Git also names each file below it.
		below := !strings.ContainsAny(glob, "*?[")
		for _, name := range names {
			if isASCII(pattern) && isASCII(name) {
				continue
			}
			matches, err := matchFolders(strings.Split(glob, "/"), strings.Split(foldName(name), "/"), below)
			if err != nil {
				return nil, fmt.Errorf("read the pattern %q: %w", pattern, err)
			}
			if matches {
				found = append(found, name)
			}
		}
	}
	return found, nil
}

func matchFolders(pattern, name []string, below bool) (bool, error) {
	switch {
	case len(pattern) == 0:
		return len(name) == 0 || below, nil
	case pattern[0] == "**" && len(pattern) == 1:
		return len(name) > 0, nil
	case pattern[0] == "**":
		for skipped := range len(name) {
			if matches, err := matchFolders(pattern[1:], name[skipped:], below); matches || err != nil {
				return matches, err
			}
		}
		return false, nil
	case len(name) == 0:
		return false, nil
	}
	matches, err := path.Match(pattern[0], name[0])
	if !matches || err != nil {
		return false, err
	}
	return matchFolders(pattern[1:], name[1:], below)
}
