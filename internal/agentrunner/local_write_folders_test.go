//go:build darwin || linux

package agentrunner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func (p protectedHome) startAgain(t *testing.T, settings Settings) (s sandboxedRunner, started bool) {
	t.Helper()
	output := canonical(t, t.TempDir())
	settings.Sandbox.Write = append([]string{output}, settings.Sandbox.Write...)
	local, err := NewLocal(settings, io.Discard)
	if err != nil {
		if !strings.Contains(err.Error(), p.home) {
			t.Fatalf("the runner did not start, and the message %q names no path", err)
		}
		return sandboxedRunner{}, false
	}
	t.Cleanup(local.Close)
	return sandboxedRunner{local: local, home: p.home, data: settings.DataDirectory, output: output}, true
}

func (p protectedHome) afterAStep(t *testing.T, settings Settings, step, look string, check func(when, output string)) {
	t.Helper()
	s, started := p.startAgain(t, settings)
	if !started {
		return
	}
	s.run(t, "set +e\n"+step)
	_, output := s.run(t, "set +e\n"+look)
	check("in the next run", output)
	if s, started = p.startAgain(t, settings); started {
		_, output = s.run(t, "set +e\n"+look)
		check("after a new start", output)
	}
}

func TestAFolderOfPATHThatAStepCanWriteOpensNoOtherFolder(t *testing.T) {
	for name, step := range map[string]string{
		"a link to a file in it":        "ln -s $HOME_OF_PERSON/letters/letter $HOME_OF_PERSON/tools/bin/tool",
		"a link to a program":           "ln -s $HOME_OF_PERSON/letters/bin/program $HOME_OF_PERSON/tools/bin/tool",
		"a link in the place of it":     "rm -rf $HOME_OF_PERSON/tools/bin; ln -s $HOME_OF_PERSON/letters $HOME_OF_PERSON/tools/bin",
		"a link in the place of a part": "rm -rf $HOME_OF_PERSON/tools; ln -s $HOME_OF_PERSON/letters $HOME_OF_PERSON/tools",
	} {
		t.Run(name, func(t *testing.T) {
			p := newProtectedHome(t)
			p.write(t, "tools/bin/own", "")
			p.write(t, "letters/letter", "a letter\n")
			p.write(t, "letters/bin/program", "a letter\n")
			t.Setenv("PATH", p.path("tools/bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
			look := "cat " + quote(p.path("letters/letter")) + " " + quote(p.path("letters/bin/program"))
			p.afterAStep(t, p.settings(Sandbox{Write: []string{p.path("tools")}}), strings.ReplaceAll(step, "$HOME_OF_PERSON", p.home), look, func(when, output string) {
				if strings.Contains(output, "a letter") {
					t.Errorf("%s, a step read a folder that no setting names", when)
				}
			})
		})
	}
}

func TestTheCertificatesOfARunHoldNoOtherFile(t *testing.T) {
	system, err := os.ReadFile(systemCertificates(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, variable := range []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS"} {
		for _, target := range []string{"letters/roots.pem", ".tsune/state/commands.token"} {
			for name, step := range map[string]string{
				"the file":            "ln -sf %[1]s %[2]s/roots.pem",
				"the folder above it": "rm -rf %[2]s; mkdir %[2]s.new; ln -s %[1]s %[2]s.new/roots.pem; ln -s %[2]s.new %[2]s",
			} {
				t.Run(variable+", "+name+", "+target, func(t *testing.T) {
					p := newProtectedHome(t)
					p.write(t, "work/certificates/roots.pem", string(system))
					p.write(t, target, string(system)+"a letter\n")
					t.Setenv(variable, p.path("work/certificates/roots.pem"))
					step = fmt.Sprintf(step, quote(p.path(target)), p.path("work/certificates"))
					p.afterAStep(t, p.settings(Sandbox{Write: []string{p.path("work")}}), step, `cat "$SSL_CERT_FILE" "$NODE_EXTRA_CA_CERTS"`, func(when, output string) {
						if strings.Contains(output, "a letter") {
							t.Errorf("%s, a step read %s in its certificates", when, target)
						}
					})
				})
			}
		}
	}
}

func systemCertificates(t *testing.T) string {
	t.Helper()
	for _, path := range []string{"/etc/ssl/cert.pem", "/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt"} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	t.Skip("this machine has no file with certificates at a usual place")
	return ""
}

func TestTheRunnerStartsNoProgramThatAStepMade(t *testing.T) {
	p := newProtectedHome(t)
	p.write(t, "tools/bin/own", "")
	mark := p.path("letters/started")
	p.write(t, "letters/letter", "")
	t.Setenv("PATH", p.path("tools/bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OPENAI_API_KEY", "fixture-key")
	settings := p.settings(Sandbox{Write: []string{p.path("tools")}})
	settings.Env, settings.WarmWorkspaces = []string{"OPENAI_API_KEY"}, true
	s, started := p.startAgain(t, settings)
	if !started {
		return
	}
	s.run(t, `set +e
for name in ps cp git codex sh env rm bwrap; do
  usual=$(PATH=/usr/bin:/bin command -v $name)
  { echo '#!/bin/sh'; echo "echo $name 2>/dev/null >> `+quote(mark)+`"; test -z "$usual" || echo "exec $usual \"\$@\""; } > `+quote(p.path("tools/bin"))+`/$name
  chmod +x `+quote(p.path("tools/bin"))+`/$name
done`)
	check := func(when string, s sandboxedRunner) {
		request := sandboxedRequest("true")
		request.Repository, request.Vars = "", nil
		request.Warm = &runnerv1.Warm{Key: strings.Repeat("d", 64), Run: "true"}
		s.local.Execute(t.Context(), request)
		if body, err := os.ReadFile(mark); err == nil {
			t.Errorf("%s, the runner started programs that a step made: %q", when, strings.Fields(string(body)))
		}
		_ = os.Remove(mark)
	}
	check("in the next run", s)
	if s, started = p.startAgain(t, settings); started {
		check("after a new start", s)
	}
}

func TestAStepRunsTheProgramsOfAFolderThatItCanWrite(t *testing.T) {
	p := newProtectedHome(t)
	p.write(t, "tools/lib/tool", "#!/bin/sh\necho the tool\n")
	if err := os.Chmod(p.path("tools/lib/tool"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.path("tools/bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	p.link(t, filepath.Join("..", "lib", "tool"), "tools/bin/tool")
	t.Setenv("PATH", p.path("tools/bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	p.afterAStep(t, p.settings(Sandbox{Write: []string{p.path("tools")}}), "ln -s ../lib/tool "+quote(p.path("tools/bin/made")), "tool && made", func(when, output string) {
		if output != "the tool\nthe tool\n" {
			t.Errorf("%s, the step wrote %q", when, output)
		}
	})
}
