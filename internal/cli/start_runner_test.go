package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane"
	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/identity"
)

const withoutSandbox = "sandbox:\n  enabled: false\n"

func newMachineWithoutASandbox(t *testing.T) (folder string) {
	t.Helper()
	folder = newMachine(t)
	fakegh.Install(t, "octo")
	writeConfigFile(t, folder, "runner.yaml", withoutSandbox)
	return folder
}

func runnersOf(t *testing.T, server *runningStart, folder string, client *http.Client) []*tsunev1.Runner {
	t.Helper()
	request := connect.NewRequest(&tsunev1.ListRunnersRequest{})
	request.Header().Set("Authorization", "Bearer "+readTokenFile(t, filepath.Join(folder, "config.yaml")))
	response, err := tsunev1connect.NewRunnerServiceClient(client, server.url+"/api").ListRunners(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg.Runners
}

func waitForRunner(t *testing.T, server *runningStart, folder string, matches func(*tsunev1.Runner) bool) *tsunev1.Runner {
	t.Helper()
	return waitForRunnerWith(t, http.DefaultClient, server, folder, matches)
}

func waitForRunnerWith(t *testing.T, client *http.Client, server *runningStart, folder string, matches func(*tsunev1.Runner) bool) *tsunev1.Runner {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		runners := runnersOf(t, server, folder, client)
		if at := slices.IndexFunc(runners, func(runner *tsunev1.Runner) bool { return runner.Online && matches(runner) }); at >= 0 {
			return runners[at]
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server has the runners %v, want the one of start:\n%s", runners, logOf(server))
		}
	}
}

func anyRunner(*tsunev1.Runner) bool { return true }

func TestTheTokenOfTheRunnerOfStartIsNowhere(t *testing.T) {
	folder := newMachineWithoutASandbox(t)
	server := startWithRunner(t)
	name := waitForRunner(t, server, folder, anyRunner).Name

	commands, whole := readTokenFile(t, filepath.Join(folder, "config.yaml")), regexp.MustCompile(identity.TokenPrefix+`[0-9a-f]{64}`)
	for file, body := range contents(t, folder) {
		for _, token := range whole.FindAllString(body, -1) {
			if token != commands {
				t.Errorf("%s holds a token that is not the one of the commands", file)
			}
		}
	}
	for _, token := range activeTokens(t, filepath.Join(folder, "state", "config.yaml")) {
		if token.name != commandsTokenName {
			t.Errorf("the database knows the token %+v, which still works after a crash", token)
		}
	}
	if code, output := run(t, "token", "create", name, "--runner"); code == 0 {
		t.Errorf("code = 0, want no token of a person with the name of this runner:\n%s", output)
	}
	server.wait(t)
	if log := logOf(server); strings.Contains(log, identity.TokenPrefix) {
		t.Errorf("the log shows a token:\n%s", log)
	}
}

func TestAServerWithNoRunnerReadsNothingOfARunner(t *testing.T) {
	folder := newMachine(t)
	fakegh.Install(t, "octo")
	t.Setenv("ANTHROPIC_API_KEY", "fixture-key")
	writeConfigFile(t, folder, "runner.yaml", "no_such_key: 1\n")
	server := startWith(t, "--no-runner")
	mustRun(t, "reload")
	if runners := runnersOf(t, server, folder, http.DefaultClient); len(runners) != 0 {
		t.Errorf("the runners are %v, want none", runners)
	}
	server.wait(t)
	for _, about := range []string{"runner.yaml", "harness", "ANTHROPIC_API_KEY"} {
		if lines := linesWith(logOf(server), about); len(lines) != 0 {
			t.Errorf("a server that runs no steps talks about them: %q", lines)
		}
	}
	wantAbsent(t, filepath.Join(folder, "state", "runner"))
}

func TestTheRunnerOfStartFollowsTheRunnerFileBesideTheSettingsOfTheServer(t *testing.T) {
	writeConfigFile(t, newMachine(t), "runner.yaml", "labels: [wrong]\n")
	fakegh.Install(t, "octo")
	folder := t.TempDir()
	flag := "--config=" + writeConfigFile(t, folder, "config.yaml", "")
	writeConfigFile(t, folder, "runner.yaml", "slots: 3\n"+withoutSandbox)
	server := startWithRunner(t, flag)
	before := waitForRunner(t, server, folder, anyRunner)
	if before.Slots != 3 || len(before.Labels) != 0 {
		t.Errorf("the runner is %v, want the 3 slots of runner.yaml and no label", before)
	}
	server.wait(t)

	writeConfigFile(t, folder, "runner.yaml", "labels: [mac]\n"+withoutSandbox)
	server = startWithRunner(t, flag)
	after := waitForRunner(t, server, folder, func(runner *tsunev1.Runner) bool { return slices.Equal(runner.Labels, []string{"mac"}) })
	if after.Name != before.Name {
		t.Errorf("the runner was %q and is %q, so it cannot report the runs that it lost", before.Name, after.Name)
	}
	server.wait(t)
}

func TestAStartWhoseRunnerCannotWorkEndsWithTheReason(t *testing.T) {
	for name, test := range map[string]struct {
		settings string
		want     []string
	}{
		"a wrong key":                     {"no_such_key: 1\n", []string{"no_such_key"}},
		"a variable that is not set":      {"env: [NO_SUCH_VARIABLE]\n", []string{"NO_SUCH_VARIABLE"}},
		"a credential that is not set":    {"credentials:\n  - name: NO_SUCH_KEY\n    hosts: [api.example.test]\n", []string{"NO_SUCH_KEY"}},
		"a data directory that is a file": {"data_directory: blocked\n", []string{"blocked"}},
		"settings for another server":     {"control_plane: https://tsune.example.com\n", []string{"control_plane", "https://tsune.example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			folder := newMachine(t)
			fakegh.Install(t, "octo")
			writeConfigFile(t, folder, "blocked", "")
			path := writeConfigFile(t, folder, "runner.yaml", test.settings)

			code, output := run(t, "start")

			if code == 0 || strings.Contains(output, "listening on") {
				t.Errorf("code = %d, want no server, because its runner cannot work:\n%s", code, output)
			}
			wantAll(t, output, append(test.want, path, "--no-runner")...)
			startWith(t, "--no-runner").wait(t)
		})
	}
}

func TestOneFolderHasOneRunner(t *testing.T) {
	for name, settings := range map[string]string{"on this machine": withoutSandbox, "in Docker": "docker:\n  image: tsune-runner:latest\n"} {
		t.Run("two starts "+name, func(t *testing.T) {
			folder := newMachine(t)
			fakegh.Install(t, "octo")
			installFakeDockerCLI(t, `{"runc":{"path":"runc"}}`)
			writeConfigFile(t, folder, "runner.yaml", settings)
			first := startWithRunner(t)
			waitForRunner(t, first, folder, anyRunner)

			code, output := run(t, "start", "--gh-login=no")

			if code == 0 || strings.Contains(output, "listening on") {
				t.Errorf("code = %d, want no second runner with the data of the first:\n%s", code, output)
			}
			wantAll(t, output, "already runs in this folder", filepath.Join(folder, "state", "runner"))
			if strings.Contains(output, "--no-runner") {
				t.Errorf("start sends the person to a second server on the same database:\n%s", output)
			}
			if _, err := os.Stat(filepath.Join(folder, "state", "gh-login")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("err = %v, want no answer from a start that was refused", err)
			}
			mustRun(t, "reload")
			first.wait(t)
			startWithRunner(t).wait(t)
		})
	}
	t.Run("a runner beside a start", func(t *testing.T) {
		folder := newMachineWithoutASandbox(t)
		server := startWithRunner(t)
		waitForRunner(t, server, folder, anyRunner)
		writeConfigFile(t, folder, "state/runner.token", mustRun(t, "token", "create", "second", "--runner"))
		writeConfigFile(t, folder, "runner.yaml", "control_plane: "+server.url+"\n"+withoutSandbox)
		code, output := run(t, "runner", "start")
		if code == 0 {
			t.Errorf("code = 0, want an error:\n%s", output)
		}
		wantAll(t, output, filepath.Join(folder, "state", "runner"), "tsune start")
		server.wait(t)
	})
}

func TestAStartWithNoCodingAgentOnlyWarns(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	folder := newMachineWithoutASandbox(t)
	server := startWithRunner(t)
	if runner := waitForRunner(t, server, folder, anyRunner); !slices.Equal(runner.Harnesses, []string{"steps"}) {
		t.Fatalf("the runner has %q, so this test proves nothing", runner.Harnesses)
	}
	server.wait(t)
	if lines := linesWith(logOf(server), "warning", "PATH", "claude", "install"); len(lines) != 1 {
		t.Errorf("%d lines name the agents to install, want 1:\n%s", len(lines), logOf(server))
	}
}

func TestTheRunnerOfStartReachesAServerWithACertificateForAnotherName(t *testing.T) {
	folder := newMachineWithoutASandbox(t)
	settings, client := writeCertificateFor(t, t.TempDir(), "tsune.example.com")
	writeConfigFile(t, folder, "config.yaml", "server:\n"+settings)
	server := startWithRunner(t)
	waitForRunnerWith(t, client, server, folder, anyRunner)
	server.wait(t)
}

func writeCertificateFor(t *testing.T, directory, name string) (settings string, trusting *http.Client) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	signed, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(signed)
	if err != nil {
		t.Fatal(err)
	}
	certPath := writeConfigFile(t, directory, "cert.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed})))
	keyPath := writeConfigFile(t, directory, "key.pem", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})))
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: name}}
	t.Cleanup(transport.CloseIdleConnections)
	return "  tls_cert: " + certPath + "\n  tls_key: " + keyPath + "\n", &http.Client{Transport: transport}
}

func TestStartNamesEachExportedKeyThatItsStepsUse(t *testing.T) {
	names := []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"}
	for name, exported := range map[string][]string{"every key": names, "no key": nil} {
		t.Run(name, func(t *testing.T) {
			folder := newMachineWithoutASandbox(t)
			for _, key := range names {
				t.Setenv(key, "")
			}
			for _, key := range exported {
				t.Setenv(key, "value-of-"+key)
			}
			server := startWithRunner(t)
			waitForRunner(t, server, folder, anyRunner)
			server.wait(t)
			for _, key := range exported {
				if lines := linesWith(logOf(server), key, "api."); len(lines) != 1 {
					t.Errorf("%d lines say that the steps use %s and where it goes, want 1:\n%s", len(lines), key, logOf(server))
				}
			}
			if warned := len(linesWith(logOf(server), "warning", "no way to sign in")) == 1; warned != (len(exported) == 0) {
				t.Errorf("start warns that no agent can sign in: %t:\n%s", warned, logOf(server))
			}
			for file, body := range contents(t, folder) {
				if strings.Contains(body, "value-of-") {
					t.Errorf("%s holds the value of a key", file)
				}
			}
			if strings.Contains(logOf(server), "value-of-") {
				t.Error("the log shows the value of a key")
			}
		})
	}
}

func TestOnlyAWholeServerOnSQLiteRunsSteps(t *testing.T) {
	const postgres = "postgres://db.example.com/tsune"
	for name, test := range map[string]struct {
		role     controlplane.Role
		database string
		noRunner bool
		want     bool
	}{
		"SQLite":                 {controlplane.RoleAll, "/data/jobs.db", false, true},
		"SQLite, --no-runner":    {controlplane.RoleAll, "/data/jobs.db", true, false},
		"PostgreSQL":             {controlplane.RoleAll, postgres, false, false},
		"PostgreSQL, one role":   {controlplane.RoleAPI, postgres, false, false},
		"one role, on any other": {controlplane.RoleAPI, "/data/jobs.db", false, false},
	} {
		settings := config.Config{Server: config.Server{Database: test.database}}
		if got := runsSteps(test.role, settings, startFlags{noRunner: test.noRunner}); got != test.want {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
}
