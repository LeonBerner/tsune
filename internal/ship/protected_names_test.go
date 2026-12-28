package ship

import (
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

// These are all the characters that APFS without case sensitivity takes for letters of ASCII.
const (
	longS   = "\u017f"
	kelvin  = "\u212a"
	sharpS  = "\u00df"
	bigSS   = "\u1e9e"
	ligFF   = "\ufb00"
	ligFI   = "\ufb01"
	ligFL   = "\ufb02"
	ligFFI  = "\ufb03"
	ligFFL  = "\ufb04"
	ligLST  = "\ufb05"
	ligST   = "\ufb06"
	oneChar = "d\u00e9ploy"
	twoChar = "de\u0301ploy"
)

var plainNames = []string{
	"\uff21GENTS.md", "\u0410GENTS.md", "AGENTS.md\u200b", "AGEN\u200dTS.md", "AGENTS\u0301.md", "AGENT\u0161.md", "AGENT" + sharpS + ".md",
	"docs/CLAUD\u0415.md", "Gemf\u0131le", "package.js\u03bfn", "docs/" + ligFL + "ow.md",
}

func requireOneFindingEach(t *testing.T, where string, findings, names []string) {
	t.Helper()
	for _, name := range names {
		if !slices.ContainsFunc(findings, func(finding string) bool { return strings.HasSuffix(finding, " "+name) }) {
			t.Errorf("%s: no finding for %+q", where, name)
		}
	}
	if len(findings) != len(names) {
		t.Errorf("%s: %d findings %+q, want %d", where, len(findings), findings, len(names))
	}
}

func TestTheTripwireReadsANameAsAMacDoes(t *testing.T) {
	files := []string{
		"AGENT" + longS + ".md", "docs/agent" + longS + ".md", "AGENT" + longS + ".override.md",
		".mcp.j" + longS + "on", "CODEOWNER" + longS, "docs/codeowner" + longS,
		".github/wor" + kelvin + "flows/ci.yml", ".github/work" + ligFL + "ows/ci.yml", ".forgejo/action" + longS + "/build/action.yml",
		".t" + longS + "une/agents/reviewer.md", ".T" + longS + "UNE/chec" + kelvin + "s.yaml",
		"db/migration" + longS + "/1.txt", "db/1." + longS + "ql", longS + "chema/1.sql",
	}
	links := []string{"tools/migration" + longS, ".gitea/work" + ligFL + "ows"}
	repo := namedRepo(t, slices.Concat(files, plainNames), links...)
	step, err := CheckTripwire(t.Context(), repoGit(repo), "main")
	if err != nil {
		t.Fatal(err)
	}
	requireOneFindingEach(t, "the step", step, slices.Concat(files, links))
	requireOneFindingEach(t, "the last look", TripwireFindings(run(t, repo, "diff", "main...HEAD")+"\n"), slices.Concat(files, links))

	atTheFolder := namedRepo(t, nil, ".t"+longS+"une")
	if step, err = CheckTripwire(t.Context(), repoGit(atTheFolder), "main"); err != nil {
		t.Fatal(err)
	}
	requireOneFindingEach(t, "a link at the folder itself", step, []string{".t" + longS + "une"})
}

func TestThePushGuardReadsANameAsAMacDoes(t *testing.T) {
	for _, test := range []struct {
		name         string
		policy       func(*runnerv1.PushGuard)
		files, links []string
		plain        []string
	}{
		{"the default policy", nil, []string{
			"AGENT" + longS + ".md", "docs/agent" + longS + ".md", ".mcp.j" + longS + "on",
			"pac" + kelvin + "age.json", "web/pac" + kelvin + "age-loc" + kelvin + ".json", "yarn.loc" + kelvin, "pnpm-loc" + kelvin + ".yaml",
			"go." + longS + "um", "Cargo.loc" + kelvin, "poetry.loc" + kelvin, "requirement" + longS + "-dev.txt",
			"Gem" + ligFI + "le", "compo" + longS + "er.json",
		}, nil, plainNames},
		{"the folders of a team", protects("**/secrets/**", "apps/*/deploy/**", "pass/**", "office/**", "affluent/**", "staff/*.md", "best/**"),
			[]string{
				"docs/" + longS + "ecrets/a.txt", "app" + longS + "/web/deploy/a.txt", "pa" + sharpS + "/a.txt", "PA" + bigSS + "/b.txt",
				"o" + ligFFI + "ce/a.txt", "a" + ligFFL + "uent/a.txt", "sta" + ligFF + "/a.md", "be" + ligST + "/a.txt", "be" + ligLST + "/b.txt",
			}, []string{"web/" + longS + "ecrets"}, []string{"sta" + ligFF + "/a.txt", "sta" + ligFF + "/more/a.md", "app" + longS + "/a/b/deploy/a.txt"}},
		{"a folder with one character for the letter", protects(oneChar + "/**"),
			[]string{oneChar + "/a.txt", twoChar + "/b.txt", "D\u00c9PLOY/c.txt", "DE\u0301PLOY/d.txt"}, nil, []string{"deploy/a.txt", "d\u00e8ploy/a.txt"}},
		{"a folder with two characters for the letter", protects(twoChar + "/**"),
			[]string{oneChar + "/a.txt", twoChar + "/b.txt", "D\u00c9PLOY/c.txt", "DE\u0301PLOY/d.txt"}, nil, []string{"deploy/a.txt", "d\u00e8ploy/a.txt"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := namedRepo(t, slices.Concat(test.files, test.plain), test.links...)
			requireOneFindingEach(t, "the push guard", findings(t, guardOf(repo, test.policy)), slices.Concat(test.files, test.links))
		})
	}
}
