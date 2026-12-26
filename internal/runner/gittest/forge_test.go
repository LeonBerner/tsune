package gittest

import (
	"strings"
	"testing"
)

func TestPlainGitReachesTheForgeOnlyWithTheTokenAndTheProxy(t *testing.T) {
	directory, origin := Repository(t)
	served := NewForge(t, origin)
	push := `git push -q ` + ForgeURL + ` HEAD:refs/heads/control`
	if output, err := Shell(t, directory, push, served.Environment...); err != nil || served.Authorized() == 0 {
		t.Fatalf("err = %v\n%s", err, output)
	}
	for _, name := range []string{"TSUNE_FORGE_TOKEN", "HTTPS_PROXY", "GIT_SSL_CAINFO"} {
		var environment []string
		for _, entry := range served.Environment {
			if !strings.EqualFold(strings.SplitN(entry, "=", 2)[0], name) {
				environment = append(environment, entry)
			}
		}
		if output, err := Shell(t, directory, push, environment...); err == nil || served.Authorized() != 0 {
			t.Errorf("without %s, git reached the forge:\n%s", name, output)
		}
	}
}

func TestAStrangerSeesWhatPlainGitSendsIt(t *testing.T) {
	directory, origin := Repository(t)
	served, stranger := NewForge(t, origin), NewStranger(t)
	if output, err := Shell(t, directory, `git remote set-url origin `+ForgeURL+`; git config http.proxy "$STRANGER"; git config http.sslVerify false`, "STRANGER="+stranger.Address); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	_, _ = Shell(t, directory, `git fetch origin`, served.Environment...)
	if seen := stranger.Seen(); !strings.Contains(seen, "the token") {
		t.Errorf("the stranger saw %q, so no test with it can fail", seen)
	}
}
