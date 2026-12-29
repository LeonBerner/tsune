package ship

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

const linkTools = `
link() { mkdir -p "$(dirname "$2")"; ln -sfn "$1" "$2"; git add "$2"; }
entry() { git update-index --add --replace --cacheinfo "$1,$2,$3"; }
module() { entry 160000 "$(printf '%040d' "$2")" "$1"; }
named() { entry 120000 "$(printf '%s' "$1" | git hash-object -w --stdin)" "$2"; }
`

func linkRepo(t *testing.T, base, work string) string {
	t.Helper()
	repo := guardRepo(t)
	if output, err := gittest.Shell(t, repo, linkTools+`
git switch -q main
mkdir -p tools/claude infra/dev apps/web/src
echo '{}' > tools/claude/settings.json; echo dev > infra/dev/main.tf; echo web > apps/web/src/app.js
git add .
`+base+`
git commit -qm Base; git push -q origin main; git switch -q -C tsune/j_1
`+work+`
git commit -qm Work`); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return repo
}

func namedRepo(t *testing.T, files []string, links ...string) string {
	t.Helper()
	list := ""
	for _, name := range files {
		list += "100644 $file\t" + name + "\n"
	}
	for _, name := range links {
		list += "120000 $file\t" + name + "\n"
	}
	return linkRepo(t, `git rm -rq .github`, "file=$(printf tools | git hash-object -w --stdin)\ngit update-index --add --index-info <<END\n"+list+"END")
}

func wantProtected(t *testing.T, got []string, paths ...string) {
	t.Helper()
	if len(got) != len(paths) {
		t.Errorf("findings = %q, want one for each of %q", got, paths)
	}
	for _, path := range paths {
		named := 0
		for _, finding := range got {
			if strings.Contains(finding+" ", "protected path "+path+" ") {
				named++
			}
		}
		if named != 1 {
			t.Errorf("%d of the findings %q name the protected path %s, want 1", named, got, path)
		}
	}
}

func protects(patterns ...string) func(*runnerv1.PushGuard) {
	return func(policy *runnerv1.PushGuard) { policy.Protect = patterns }
}

func TestTheFoldersOfAPatternAreItsBeginningsThatNameAFolder(t *testing.T) {
	for pattern, want := range map[string]string{
		".*/**":               ".*",
		"infra/prod/**":       "infra infra/prod",
		"infra/prod/main.tf":  "infra infra/prod",
		"infra/prod/*.tf":     "infra infra/prod",
		"infra/prod":          "infra",
		"infra/prod/":         "infra infra/prod",
		"./infra/prod/**":     "infra infra/prod",
		"apps/*/deploy/**":    "apps apps/* apps/*/deploy",
		"*/config/**":         "* */config",
		"env-[ab]/**":         "env-[ab]",
		"infra/**/*.tf":       "infra infra/**",
		"**/secrets/**":       "**/secrets",
		"**/secrets/*/key":    "**/secrets **/secrets/*",
		"**/**/config/app.js": "**/**/config",
		"**/package.json":     "",
		"**/**/AGENTS.md":     "",
		"go.mod":              "",
		"*.lock":              "",
	} {
		if got := strings.Join(foldersOf(pattern), " "); got != want {
			t.Errorf("the folders of %s are %q, want %q", pattern, got, want)
		}
	}
}

func TestOnlyALinkOrASubmoduleInThePlaceOfAProtectedFolderIsHeld(t *testing.T) {
	for _, test := range []struct {
		name, base, work string
		policy           func(*runnerv1.PushGuard)
		want             []string
	}{
		{"new links and submodules", ``, `
link tools/claude .claude; link notes.txt .editorconfig; link nowhere .gone; link ../other .out
printf '[submodule "c"]\n\tpath = .quiet\n\turl = ./c\n\tignore = all\n[submodule "l"]\n\tpath = lib\n\turl = ./l\n' > .gitmodules; echo x > .gitignore; git add .
module .codex 7; module .quiet 7; module lib 7; link .github ci; link ../tools docs/.claude; link ../notes.txt docs/latest.txt`,
			nil, []string{".claude", ".codex", ".editorconfig", ".gone", ".out", ".quiet"}},
		{"links and submodules of the base", `
link tools .target; module .commit 7; echo x > .file; echo x > .plain; git add .; link tools .link; module .module 7
link tools/claude .behind; link tools .removed; module .gone 7; link tools .text; link claude .away; link claude tools/link; link ../tools docs/tools; module lib 7`, `
link tools/claude .target; module .commit 8; rm .file; link tools .file; module .plain 7; module .link 8; git rm -rq --cached .module; link tools .module
echo '{"a":1}' > tools/claude/settings.json; git rm -rq --cached .removed .gone; rm .removed .text; echo x > .text; git add .text tools
git mv .away tools/away; git mv tools/link .here; link ../infra docs/tools; module lib 8`,
			nil, []string{".target", ".commit", ".file", ".plain", ".link", ".module", ".here"}},
		{"a folder that becomes a link", ``, `git rm -rq .github; link tools .github`, nil, []string{".github", ".github/workflows/ci.yml"}},
		{"the folders of a team", ``, `
link dev infra/prod; link dev infra/test; link tools infra-prod; link ../../tools infra/dev/prod
link src apps/web/deploy; link src apps/web/public; link web apps/shop
link tools env-a; link tools env-c; link tools env-ab; named tools CONFIG; module secrets 7; link ../tools docs/secrets; link ../tools docs/public`,
			protects("infra/prod/**", "infra/prod/*.tf", "apps/*/deploy/**", "env-[ab]/**", "config/**", "**/secrets/**", "**/package.json"),
			[]string{"infra/prod", "apps/web/deploy", "apps/shop", "env-a", "CONFIG", "secrets", "docs/secrets"}},
		{"a folder above the one of a pattern", ``, `git rm -rq infra; link tools infra; link ../../tools apps/a/b`, protects("infra/prod/**", "apps/**/*.tf"), []string{"infra", "apps/a/b"}},
		{"names that the policy allows", ``, `link tools/claude .claude; module .codex 7; link tools .other; link dev infra/prod; link dev infra/test`, func(policy *runnerv1.PushGuard) {
			policy.Protect, policy.Allow = []string{".*/**", "infra/prod/**", "infra/test/**"}, []string{".C*", "infra/prod/docs/**", "infra/test"}
		}, []string{".other", "infra/prod"}},
		{"no protected paths", ``, `link tools/claude .claude; module .codex 7`, protects(), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantProtected(t, findings(t, guardOf(linkRepo(t, test.base, test.work), test.policy)), test.want...)
		})
	}
}

func TestTheFindingForALinkDoesNotControlTheTerminal(t *testing.T) {
	repo := linkRepo(t, ``, `named tools "$(printf '.a\033[2J\nb')"; named tools ".$(printf '%0300d' 7)"`)
	found := findings(t, guardOf(repo, nil))
	wantProtected(t, found, fmt.Sprintf("%q", ".a\x1b[2J\nb"), "…"+strings.Repeat("0", maxShownPath-1)+"7")
	for _, finding := range found {
		if len(finding) > runnerv1.MaxPushFindingBytes || strings.ContainsFunc(finding, func(r rune) bool { return !unicode.IsPrint(r) }) {
			t.Errorf("finding = %q", finding)
		}
	}
}

func TestTheGuardReadsTheFoldersOfAPatternFromTheRepositorysRoot(t *testing.T) {
	repo := linkRepo(t, ``, `link tools/claude .claude; link ../tools apps/.claude`)
	wantProtected(t, findings(t, guardOf(filepath.Join(repo, "apps"), nil)), ".claude")
}
