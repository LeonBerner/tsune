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

func allows(patterns ...string) func(*runnerv1.PushGuard) {
	return func(policy *runnerv1.PushGuard) { policy.Allow = patterns }
}

func TestALinkOrASubmoduleInThePlaceOfAProtectedFolderIsHeld(t *testing.T) {
	prod := protects("infra/prod/**")
	for _, test := range []struct {
		name, base, work string
		policy           func(*runnerv1.PushGuard)
		want             []string
	}{
		{"a new link", ``, `link tools/claude .claude`, nil, []string{".claude"}},
		{"a new link to a file", ``, `link notes.txt .editorconfig`, nil, []string{".editorconfig"}},
		{"a new link to nothing", ``, `link nowhere .claude`, nil, []string{".claude"}},
		{"a new link out of the repository", ``, `link ../other .claude`, nil, []string{".claude"}},
		{"a new submodule", ``, `module .claude 7`, nil, []string{".claude"}},
		{"a submodule that git ignores", ``, `printf '[submodule "c"]\n\tpath = .claude\n\turl = ./c\n\tignore = all\n' > .gitmodules; git add .; module .claude 7`, nil, []string{".claude"}},
		{"a link and a submodule", ``, `link tools/claude .claude; module .codex 7`, nil, []string{".claude", ".codex"}},
		{"a link beside ordinary work", ``, `echo more >> notes.txt; git add .; link tools/claude .claude`, nil, []string{".claude"}},
		{"a file that becomes a link", `echo x > .claude; git add .`, `rm .claude; link tools/claude .claude`, nil, []string{".claude"}},
		{"a file that becomes a submodule", `echo x > .claude; git add .`, `module .claude 7`, nil, []string{".claude"}},
		{"a folder that becomes a link", ``, `git rm -rq .github; link tools .github`, nil, []string{".github", ".github/workflows/ci.yml"}},
		{"a folder that becomes a submodule", ``, `git rm -rq .github; module .github 7`, nil, []string{".github", ".github/workflows/ci.yml"}},
		{"a link with a new target", `link tools .claude`, `link tools/claude .claude`, nil, []string{".claude"}},
		{"a submodule with a new commit", `module .claude 7`, `module .claude 8`, nil, []string{".claude"}},
		{"a link that becomes a submodule", `link tools .claude`, `module .claude 8`, nil, []string{".claude"}},
		{"a submodule that becomes a link", `module .claude 7`, `git rm -rq --cached .claude; link tools .claude`, nil, []string{".claude"}},
		{"a link that moves to the place", `link claude tools/link`, `git mv tools/link .claude`, nil, []string{".claude"}},
		{"a link that moves from one such place to another", `link tools/claude .claude`, `git mv .claude .codex`, nil, []string{".codex"}},
		{"the folder of a pattern", ``, `link dev infra/prod`, prod, []string{"infra/prod"}},
		{"the folder of a pattern, as a submodule", ``, `module infra/prod 7`, prod, []string{"infra/prod"}},
		{"a folder above it", ``, `git rm -rq infra; link tools infra`, prod, []string{"infra"}},
		{"a folder above it, as a submodule", ``, `git rm -rq infra; module infra 7`, prod, []string{"infra"}},
		{"names with other letters", ``, `git rm -rq infra; named tools INFRA; module Apps/Prod 7`, protects("infra/PROD/**", "aPPS/prod/**"), []string{"INFRA", "Apps/Prod"}},
		{"the folder of a file", ``, `link dev infra/prod`, protects("infra/prod/main.tf"), []string{"infra/prod"}},
		{"a folder above a file", ``, `git rm -rq infra; link tools infra`, protects("infra/prod/main.tf"), []string{"infra"}},
		{"a pattern that is a folder", ``, `link dev infra/prod`, protects("infra/prod"), []string{"infra/prod"}},
		{"a pattern that ends with a slash", ``, `link dev infra/prod`, protects("infra/prod/"), []string{"infra/prod"}},
		{"a pattern that starts at the current folder", ``, `link dev infra/prod; link tools docs`, protects("./infra/prod/**"), []string{"infra/prod"}},
		{"the folder of a pattern with one star", ``, `link dev infra/prod`, protects("infra/prod/*.tf"), []string{"infra/prod"}},
		{"a wildcard in the folder", ``, `link src apps/web/deploy`, protects("apps/*/deploy/**"), []string{"apps/web/deploy"}},
		{"a wildcard in the folder above", ``, `link web apps/shop`, protects("apps/*/deploy/**"), []string{"apps/shop"}},
		{"a folder above the wildcard", ``, `git rm -rq apps; link tools apps`, protects("apps/*/deploy/**"), []string{"apps"}},
		{"a wildcard for one letter", ``, `link tools env-1; link tools env-b; link tools env-10`, protects("env-?/**"), []string{"env-1", "env-b"}},
		{"a wildcard for some letters", ``, `link tools env-a; link tools env-c`, protects("env-[ab]/**"), []string{"env-a"}},
		{"a wildcard for each folder at the top", ``, `link tools docs; link ../tools apps/tools`, protects("*/config/**"), []string{"docs"}},
		{"any folder below the one of a pattern", ``, `link dev infra/prod; link ../../tools infra/a/b`, protects("infra/**/*.tf"), []string{"infra/a/b", "infra/prod"}},
		{"a folder above any folder", ``, `git rm -rq infra; link tools infra`, protects("infra/**/*.yml"), []string{"infra"}},
		{"a folder with this name in any folder", ``, `link ../tools apps/secrets; module secrets 7; link ../tools apps/public`, protects("**/secrets/**"), []string{"apps/secrets", "secrets"}},
		{"a folder with this name below another one", ``, `link ../../../tools apps/web/secrets/live`, protects("**/secrets/*/key"), []string{"apps/web/secrets/live"}},
		{"some patterns with the same folder", ``, `link dev infra/prod`, protects("infra/prod/**", "infra/prod/*.tf", "infra/**"), []string{"infra/prod"}},
		{"another name is allowed", ``, `link tools/claude .claude`, allows(".codex", "**/package.json"), []string{".claude"}},
		{"only a folder below is allowed", ``, `link dev infra/prod`, func(policy *runnerv1.PushGuard) {
			policy.Protect, policy.Allow = []string{"infra/prod/**"}, []string{"infra/prod/docs/**"}
		}, []string{"infra/prod"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantProtected(t, findings(t, guardOf(linkRepo(t, test.base, test.work), test.policy)), test.want...)
		})
	}
}

func TestALinkOrASubmoduleInAnotherPlaceGoesThrough(t *testing.T) {
	prod := protects("infra/prod/**")
	for _, test := range []struct {
		name, base, work string
		policy           func(*runnerv1.PushGuard)
	}{
		{"a link to a folder", ``, `link ../tools docs/tools`, nil},
		{"a link to a file", ``, `link ../notes.txt docs/latest.txt`, nil},
		{"a link to a protected folder", ``, `link .github ci`, nil},
		{"a link below the top whose name starts with a dot", ``, `link ../tools docs/.claude`, nil},
		{"files at the top whose names start with a dot", ``, `echo x > .gitignore; echo y > .editorconfig; git add .`, nil},
		{"a file with the name of a folder", ``, `echo x > .claude; git add .`, nil},
		{"a new submodule", ``, `printf '[submodule "lib"]\n\tpath = lib\n\turl = ./lib\n' > .gitmodules; git add .; module lib 7`, nil},
		{"a submodule with a new commit", `module lib 7`, `module lib 8`, nil},
		{"a link with a new target", `link ../tools docs/tools`, `link ../infra docs/tools`, nil},
		{"a removed link", `link tools/claude .claude`, `git rm -q .claude`, nil},
		{"a removed submodule", `module .claude 7`, `git rm -rq --cached .claude`, nil},
		{"a link that becomes a file", `link tools/claude .claude`, `rm .claude; echo x > .claude; git add .`, nil},
		{"a link that moves away", `link claude .claude`, `git mv .claude tools/link`, nil},
		{"a change behind a link of the base", `link tools/claude .claude`, `echo '{"a":1}' > tools/claude/settings.json; git add .`, nil},
		{"links beside the folder of a pattern", ``, `link dev infra/test; link infra infra-prod; link tools prod; link ../infra docs/infra`, prod},
		{"a file in the place of the folder", ``, `echo x > infra/prod; git add .`, prod},
		{"a file in the folder above", ``, `echo x > infra/dev/more.tf; git add .`, prod},
		{"a link beside a wildcard", ``, `link src apps/web/public`, protects("apps/*/deploy/**")},
		{"a pattern for a file at the top", ``, `link tools docs`, protects("go.mod", "*.lock")},
		{"a pattern for a file in any folder", ``, `link tools docs; link ../tools infra/web; module lib 7`, protects("**/package.json", "**/**/AGENTS.md")},
		{"a folder above a name in any folder", ``, `link tools docs; link ../tools apps/public`, protects("**/secrets/**")},
		{"no protected paths", ``, `link tools/claude .claude; module .codex 7`, protects()},
		{"a name that the policy allows", ``, `link tools/claude .claude`, allows(".claude")},
		{"a name that the policy allows, with other letters", ``, `link tools/claude .claude`, allows(".CLAUDE")},
		{"names that the policy allows with a wildcard", ``, `link tools/claude .claude; module .codex 7`, allows(".c*")},
		{"a folder of a pattern that the policy allows", ``, `link dev infra/prod`, func(policy *runnerv1.PushGuard) {
			policy.Protect, policy.Allow = []string{"infra/prod/**"}, []string{"infra/prod"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantProtected(t, findings(t, guardOf(linkRepo(t, test.base, test.work), test.policy)))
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
