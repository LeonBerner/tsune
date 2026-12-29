//go:build darwin || linux

package agentrunner

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestTheRunnerCopiesNoLoginThatAStepCanChange(t *testing.T) {
	copied := func(paths ...string) Login { return Login{Enabled: true, Copy: paths} }
	for name, test := range map[string]struct {
		login   Login
		write   string
		links   map[string]string
		refused string
	}{
		"a path in a write folder":                     {login: copied(".claude/skills"), write: ".claude", refused: "login.copy"},
		"a path that is a write folder":                {login: copied(".claude/skills"), write: ".claude/skills", refused: "login.copy"},
		"a path around a write folder":                 {login: copied(".claude"), write: ".claude/skills", refused: "login.copy"},
		"a path around a missing write folder":         {login: copied(".claude"), write: ".claude/new", refused: "login.copy"},
		"a path that a link leads into a write folder": {login: copied("tool/skills"), write: ".claude", links: map[string]string{"tool": ".claude"}, refused: "login.copy"},
		"a write folder that a link leads to":          {login: copied(".claude/skills"), write: "tool", links: map[string]string{"tool": ".claude"}, refused: "login.copy"},
		"the login of Codex":                           {login: copied(), write: ".codex", refused: "login"},
		"the login of Pi":                              {login: copied(), write: ".pi", refused: "login"},
		"a folder beside the path":                     {login: copied(".claude/skills"), write: ".claude/cache"},
		"a folder beside the login of Codex":           {login: copied(), write: ".codex/sessions"},
		"no logins":                                    {write: ".codex"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProtectedHome(t)
			for _, file := range []string{".claude/skills/file", ".claude/cache/file", ".codex/auth.json", ".codex/sessions/file", ".pi/agent/auth.json"} {
				p.write(t, file, "")
			}
			for link, target := range test.links {
				if err := os.Symlink(p.path(target), p.path(link)); err != nil {
					t.Fatal(err)
				}
			}
			settings := p.settings(Sandbox{Write: []string{p.path(test.write)}})
			settings.Login = test.login
			local, err := NewLocal(settings, io.Discard)
			if err == nil {
				local.Close()
			}
			if test.refused == "" {
				if err != nil {
					t.Errorf("the runner did not start: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the runner started")
			}
			for _, want := range []string{test.refused + ": ", "sandbox.write", p.home} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not have %q", err, want)
				}
			}
			if _, err := os.Lstat(p.path(".claude/new")); err == nil {
				t.Error("the runner made a folder before it stopped")
			}
		})
	}
}

func TestAWriteFolderAroundTheFolderOfTsuneIsTheFirstReasonNotToStart(t *testing.T) {
	p := newProtectedHome(t)
	settings := p.settings(Sandbox{Write: []string{p.home}})
	settings.Login = Login{Enabled: true}
	local, err := NewLocal(settings, io.Discard)
	if err == nil {
		local.Close()
		t.Fatal("the runner started")
	}
	if message := err.Error(); strings.Contains(message, "login") || !strings.Contains(message, p.path(".tsune")) || !strings.Contains(message, "Name another folder") {
		t.Errorf("%q does not say first that sandbox.write needs another folder", message)
	}
}
