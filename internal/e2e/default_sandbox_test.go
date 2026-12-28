package e2e

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

const (
	directly     = `curl -fsS -m 10 --noproxy '*' `
	throughProxy = `curl -fsS -m 10 --noproxy '' -x "$HTTPS_PROXY" `
	answerOnce   = `$c = $s->accept; while (<$c>) { last if /^\r?\n$/ } print $c "HTTP/1.0 200 OK\r\n\r\nown";' & `
	ownServer    = `perl -MIO::Socket::INET -e '$s = IO::Socket::INET->new(LocalAddr => "127.0.0.1", Listen => 1) or die; open F, ">", "port.new"; print F $s->sockport; close F; rename "port.new", "port"; ` + answerOnce +
		`until [ -e port ] || ! kill -0 $!; do sleep 0.1; done; ` + directly + `"http://127.0.0.1:$(cat port)/"`
	ownSocket = `perl -MIO::Socket::UNIX -e '$s = IO::Socket::UNIX->new(Local => "own", Listen => 1) or die; ` + answerOnce +
		`until [ -S own ] || ! kill -0 $!; do sleep 0.1; done; ` + directly + `--unix-socket own http://own/`
)

func TestAStepOfARunnerThatSaysNothingAboutTheSandboxReachesNothingOfThePerson(t *testing.T) {
	needSandbox(t)
	const alone = "env: [ANTHROPIC_API_KEY]\n"
	for name, test := range map[string]struct {
		settings string
		reaches  string
	}{
		"it says nothing":                    {alone, "no"},
		"it turns it off":                    {alone + "sandbox:\n  enabled: false\n", "yes"},
		"it is in tsune start, with no file": {"", "no"},
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int64
			answer := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) })
			private := httptest.NewServer(answer)
			t.Cleanup(private.Close)
			agent := serveAgent(t, answer)
			chosen := options{claude: claudeScript, oneProcess: test.settings == ""}
			found := prepare(t, chosen)
			found.runner = test.settings
			c := found.startPlaneProcess(t, chosen)

			ofThePerson := map[string]string{
				"connect to the server":                          directly + "http://" + c.address + "/healthz",
				"connect to the server through the proxy":        throughProxy + "http://" + c.address + "/healthz",
				"connect to a private address":                   directly + private.URL,
				"connect to a private address through the proxy": throughProxy + private.URL,
				"use the SSH agent":                              directly + "--unix-socket '" + agent + "' http://agent/",
				"read the token of the person":                   "cat '" + filepath.Join(found.root, "state", "commands.token") + "'",
				"write into the folder of settings":              "echo planted > '" + filepath.Join(found.root, "planted") + "'",
			}
			ofTheStep := map[string]string{
				"connect to a server of its own": ownServer,
				"use a socket of its own":        ownSocket,
				"read a program on its PATH":     "cat '" + filepath.Join(found.root, "bin", "claude") + "'",
				"write in its workspace":         "echo mine > mine",
			}
			var script strings.Builder
			for _, tries := range []map[string]string{ofThePerson, ofTheStep} {
				for what, command := range tries {
					fmt.Fprintf(&script, "      if ( %s ) > /dev/null 2>&1; then echo '%s: yes'; else echo '%s: no'; fi\n", command, what, what)
				}
			}
			writeFile(t, filepath.Join(found.root, "factory", "pipelines", "look.yaml"), "description: Test.\nsteps:\n  - name: look\n    run: |\n"+script.String(), 0o600)
			c.stop()
			c.start(t)
			if !chosen.oneProcess {
				c.startRunnerProcess(t, found.writeRunnerConfig(t, c.address, c.runnerToken))
			}
			job := c.startJob(t, "api:look", "look")
			c.waitForState(t, job.ID, jobs.Done)

			log := c.logOfItsOnlyRun(t, job.ID)
			for what := range ofThePerson {
				if !strings.Contains(log, what+": "+test.reaches) {
					t.Errorf("a step tries to %s, want %s:\n%s", what, test.reaches, log)
				}
			}
			for what := range ofTheStep {
				if !strings.Contains(log, what+": yes") {
					t.Errorf("a step tries to %s, want yes:\n%s", what, log)
				}
			}
			_, err := os.Stat(filepath.Join(found.root, "planted"))
			if outside := err == nil || asked.Load() != 0; outside != (test.reaches == "yes") {
				t.Errorf("the file of the step: %v, and the services of the person got %d requests", err, asked.Load())
			}
		})
	}
}

func needSandbox(t *testing.T) {
	t.Helper()
	if _, err := sandbox.New(sandbox.Options{Home: t.TempDir()}); err != nil {
		t.Skipf("no sandbox here: %v", err)
	}
}

func serveAgent(t *testing.T, answer http.Handler) (socket string) {
	t.Helper()
	folder, err := os.MkdirTemp("", "agent")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	socket = filepath.Join(folder, "socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: answer}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	t.Setenv("SSH_AUTH_SOCK", socket)
	return socket
}
