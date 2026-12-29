//go:build darwin || linux

package cli

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/sandboxtest"
)

func newMachineWithASandbox(t *testing.T) (folder string) {
	t.Helper()
	sandboxtest.Need(t)
	folder = newMachine(t)
	fakegh.Install(t, "octo")
	return folder
}

func freePort(t *testing.T) (address, port string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address = listener.Addr().String()
	return address, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func requireNoServer(t *testing.T, want ...string) {
	t.Helper()
	code, output := run(t, "start")
	if code == 0 || strings.Contains(output, "listening on") {
		t.Errorf("code = %d, want no server:\n%s", code, output)
	}
	wantAll(t, output, want...)
}

func TestNoSettingLetsAStepReachTheServerThatStartedIt(t *testing.T) {
	for name, host := range map[string]string{"its address": "127.0.0.1:", "localhost": "localhost:", "another loopback address": "[::1]:", "its public URL": "tsune.example.com:443"} {
		t.Run(name, func(t *testing.T) {
			folder := newMachineWithASandbox(t)
			address, port := freePort(t)
			t.Setenv(config.ListenEnv, address)
			writeConfigFile(t, folder, "config.yaml", "server:\n  public_url: https://tsune.example.com\nauth:\n  allow_token_only_public: true\n")
			entry := host
			if strings.HasSuffix(host, ":") {
				entry += port
			}
			path := writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  reach: ['"+entry+"']\n")
			requireNoServer(t, path, "sandbox.reach", entry)
		})
	}
	t.Run("another service of this machine", func(t *testing.T) {
		folder := newMachineWithASandbox(t)
		address, _ := freePort(t)
		writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  reach: ['"+address+"']\n")
		server := startWithRunner(t)
		waitForRunner(t, server, folder, anyRunner)
		server.wait(t)
	})
}

func TestStartRefusesToLetAStepWriteAFileOfTheServer(t *testing.T) {
	for name, settings := range map[string]func(t *testing.T, around string) string{
		"the database in another place": func(_ *testing.T, around string) string {
			return "server:\n  database: " + filepath.Join(around, "jobs.db") + "\n"
		},
		"the database that the variable names": func(t *testing.T, around string) string {
			t.Setenv(config.DatabaseURLEnv, filepath.Join(around, "jobs.db"))
			return ""
		},
		"the key of the GitHub App": func(t *testing.T, around string) string {
			return "github:\n  handle: tsune-bot\n  app:\n    id: 12345\n    private_key_file: " + writeTestRSAKey(t, around, "app.pem") + "\n"
		},
		"the TLS key": func(t *testing.T, around string) string {
			tls, _ := writeCertificateFor(t, around, "tsune.example.com")
			return "server:\n" + tls
		},
		"a script that prints the key of the GitHub App": func(t *testing.T, around string) string {
			writeConfigFile(t, around, "key.sh", "cat app.pem\n")
			writeTestRSAKey(t, around, "app.pem")
			return "github:\n  handle: tsune-bot\n  app:\n    id: 12345\n    private_key_command: [sh, " + filepath.Join(around, "key.sh") + "]\n"
		},
		"the factory in another place": func(_ *testing.T, around string) string {
			return "server:\n  factory: " + around + "\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := newMachineWithASandbox(t)
			around, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			writeConfigFile(t, folder, "config.yaml", settings(t, around))
			writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+around+"]\n")
			requireNoServer(t, "sandbox.write", around, "Name another folder")
		})
	}
}

func TestAFolderInAWordOfTheCommandForTheKeyStaysOpenToSandboxWrite(t *testing.T) {
	folder := newMachineWithASandbox(t)
	around, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := writeTestRSAKey(t, folder, "app.pem")
	writeConfigFile(t, around, "cache/file", "")
	writeConfigFile(t, folder, "config.yaml", "github:\n  handle: tsune-bot\n  app:\n    id: 12345\n    private_key_command: [env, HOME="+around+", cat, "+key+"]\n")
	writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+filepath.Join(around, "cache")+"]\n")
	if output := mustRun(t, "start"); !strings.Contains(output, "listening on") {
		t.Errorf("start does not listen:\n%s", output)
	}
}

func TestStartRefusesToLetAStepWriteItsSettingsFileWithAnotherName(t *testing.T) {
	newMachineWithASandbox(t)
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := writeConfigFile(t, folder, "server.yaml", "")
	writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+path+"]\n")
	code, output := run(t, "start", "--config", path)
	if code == 0 || strings.Contains(output, "listening on") {
		t.Errorf("code = %d, want no server:\n%s", code, output)
	}
	wantAll(t, output, "sandbox.write", path, "Name another folder")
}

func TestStartMakesNoFactoryFolderForAStepBesideItsSettings(t *testing.T) {
	newMachineWithASandbox(t)
	for setting, factory := range map[string]string{"the usual factory": "", "a factory in another place": "server:\n  factory: elsewhere\n"} {
		for _, name := range append(namesOfTheLoader(t), "factory") {
			t.Run(setting+", "+name, func(t *testing.T) {
				folder := canonicalFolder(t)
				path := writeConfigFile(t, folder, "config.yaml", factory)
				writeConfigFile(t, folder, "elsewhere/pipelines/README.md", "")
				writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  write: ["+name+"]\n")
				code, output := run(t, "start", "--config", path)
				if code == 0 || strings.Contains(output, "listening on") {
					t.Errorf("code = %d, want no server:\n%s", code, output)
				}
				wantAll(t, output, "sandbox.write", filepath.Join(folder, name), "Name another folder")
				wantAbsent(t, filepath.Join(folder, name))
			})
		}
	}
}
