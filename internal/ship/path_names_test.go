package ship

import (
	"slices"
	"strings"
	"testing"
)

func TestAPatternMeansTheSameForANameThatAMacReads(t *testing.T) {
	names := []string{
		"s", "s/a", "ops/s", "ops/s.txt", "ops/sub/s.txt", "ops/sub/more/s.txt", "ops-s/a.txt", "a/b/s", "a/s/b/s", "env-s/a", "env-ss/a", "docs/s*s",
	}
	var folded []string
	for _, name := range names {
		folded = append(folded, strings.ReplaceAll(name, "s", longS))
	}
	repo := namedRepo(t, slices.Concat(names, folded))
	for _, pattern := range []string{
		"s", "ops", "ops/", "./ops/s", "ops/*", "ops/**", "ops/*.txt", "ops/**/*.txt", "**/s", "**/s/**", "**/*.txt", "**", "*", "*/s", "a/**/s", "a/**/b/**/s",
		"env-?/**", "env-[rst]/a", "env-[!a]/a", "env-[^s]/a", "o**s/s", "docs/s\\*s", "S", "OPS/**/S.TXT",
	} {
		var want, got []string
		for _, finding := range findings(t, guardOf(repo, protects(pattern))) {
			name := strings.TrimPrefix(finding, "changes protected path ")
			if isASCII(name) {
				want = append(want, name)
			} else {
				got = append(got, strings.ReplaceAll(name, longS, "s"))
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s matches %q as a Mac reads the names, and Git matches %q", pattern, got, want)
		}
	}
}

func TestANameThatThePolicyAllowsIsReadAsGitReadsIt(t *testing.T) {
	repo := namedRepo(t, []string{"ops/" + longS + ".txt", "ops/" + longS + ".md"})
	guard := guardOf(repo, protects("ops/s.*"))
	guard.Policy.Allow = []string{"ops/s.txt", "ops/" + longS + ".md"}
	wantProtected(t, findings(t, guard), "ops/"+longS+".txt")
}
