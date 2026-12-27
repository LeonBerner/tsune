package gittest

import (
	"slices"
	"strings"
)

// Hidden is in each value of LeftOut, and in the address that two of its names have.
const Hidden = "fixture-hidden"

// LeftOut gives a repository settings that Tsune does not use.
const LeftOut = `
git config http.proxy http://ana:` + Hidden + `@127.0.0.1:9
git config http.https://ana:` + Hidden + `@stranger.example.test/.extraHeader 'X-Token: ` + Hidden + `'
git config url.https://ana:` + Hidden + `@stranger.example.test/.insteadOf https://forge.example.test/
git config filter.named.clean 'cat ` + Hidden + `'
`

// LinesOnSettings are the lines of output that name a setting of LeftOut. Complete says that each of
// them names all four.
func LinesOnSettings(output string) (lines []string, complete bool) {
	names := []string{"http.proxy", "extraheader", "insteadof", "filter."}
	complete = true
	for line := range strings.Lines(output) {
		named := func(name string) bool { return strings.Contains(strings.ToLower(line), name) }
		if slices.ContainsFunc(names, named) {
			lines = append(lines, line)
			complete = complete && !slices.ContainsFunc(names, func(name string) bool { return !named(name) })
		}
	}
	return lines, complete
}
