package agentrunner

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

var sandboxDenial = regexp.MustCompile(`Operation not permitted`)

var networkDenial = regexp.MustCompile(`operation not permitted`)

func requireProxyOnly(*testing.T) {}

// Every Mac has Seatbelt, so the sandbox tests fail where it cannot run.
func requireSandbox(*testing.T) {}

func (s sandboxedRunner) recordedStderr(t *testing.T, runID string) string {
	t.Helper()
	file, err := os.Open(filepath.Join(s.data, "runs", runID, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var recorded strings.Builder
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var event runner.Event
		if err := json.Unmarshal(lines.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "process.output" && event.Stream == "stderr" {
			chunk, err := base64.StdEncoding.DecodeString(event.Data)
			if err != nil {
				t.Fatal(err)
			}
			recorded.Write(chunk)
		}
	}
	return recorded.String()
}

func requireLogStream(t *testing.T) {
	t.Helper()
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	groups, err := current.GroupIds()
	if err != nil {
		t.Fatal(err)
	}
	const admin = "80"
	if !slices.Contains(groups, admin) {
		t.Skip("macOS streams its log only to an admin, and this account is not one")
	}
}

func TestSandboxedStepThatFailsRecordsWhatTheSandboxDenied(t *testing.T) {
	requireLogStream(t)
	s := newSandboxedRunner(t, Sandbox{}, "")
	secret := filepath.Join(s.home, ".ssh", "id_ed25519")
	request := sandboxedRequest("curl -sS -m 5 --noproxy '*' http://" + outside + "; cat " + quote(secret) + " || exit 1")
	result := s.local.Execute(t.Context(), request)
	if result.State != runner.StateFailed || !strings.Contains(result.Error, "Operation not permitted") {
		t.Fatalf("result = %+v", result)
	}
	recorded := s.recordedStderr(t, request.RunID)
	for _, want := range []string{
		"tsune: sandbox denied ",
		"  file-read-data " + secret + " (cat)\n",
		"Allow paths with sandbox.read / sandbox.write in runner.yaml.\n",
		"only through the proxy",
		"sandbox.reach",
	} {
		if !strings.Contains(recorded, want) {
			t.Fatalf("recorded stderr lacks %q:\n%s", want, recorded)
		}
	}
}

const findNames = `import ctypes, socket, sys
library, port = ctypes.CDLL(None), ctypes.c_uint()
bootstrap = ctypes.c_uint.in_dll(library, "bootstrap_port")
try:
    socket.getaddrinfo(sys.argv[1], None)
    print("resolver")
except OSError:
    pass
if library.bootstrap_look_up(bootstrap, b"com.apple.dnssd.service", ctypes.byref(port)) == 0:
    print("service")
`

func TestASandboxedStepLooksUpNoNameWithoutTheProxy(t *testing.T) {
	name, err := exec.Command("/usr/sbin/scutil", "--get", "LocalHostName").Output()
	if err != nil {
		t.Skipf("this machine has no name in its own network: %v", err)
	}
	own := strings.TrimSpace(string(name)) + ".local"
	usual, err := exec.Command("/usr/bin/python3", "-c", findNames, own).Output()
	if err != nil || !strings.Contains(string(usual), "service") {
		t.Fatalf("without the sandbox, a program finds %q, %v", usual, err)
	}
	if !strings.Contains(string(usual), "resolver") {
		t.Logf("the resolver does not know %s, so this run checks only the service", own)
	}
	s := newSandboxedRunner(t, Sandbox{}, "")
	if found := s.mustSucceed(t, "/usr/bin/python3 -c "+quote(findNames)+" "+quote(own)+" 2> /dev/null"); found != "" {
		t.Errorf("a step looks up names with: %q", found)
	}
}

func requireGitHub(t *testing.T) {
	t.Helper()
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("this test runs only on GitHub, because it tries to reach another machine or to listen")
	}
}

func TestAppleNetworkReachesNoOtherMachineFromAStep(t *testing.T) {
	requireGitHub(t)
	opened := freeService(t)
	opened.start(t)
	s := newSandboxedRunner(t, Sandbox{Reach: []string{opened.at("localhost")}}, "")
	for address, want := range map[string]string{
		"http://" + opened.at("127.0.0.1"): "reached",
		"https://" + outside:               `NSPOSIXErrorDomain Code=1 "Operation not permitted"`,
	} {
		result, got := s.run(t, "/usr/bin/nscurl --max-time 10 "+address)
		if !strings.Contains(got, want) {
			t.Errorf("nscurl calls %s from a step: %q, want %q in it: %+v", address, got, want, result)
		}
	}
}

const appleListener = `import Foundation
import Network
let parameters = NWParameters.tcp
parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: NWEndpoint.Port(CommandLine.arguments[1])!)
let listener = try NWListener(using: parameters)
listener.newConnectionHandler = { $0.cancel() }
listener.stateUpdateHandler = { state in
  switch state {
  case .ready, .waiting, .failed: print(state); exit(0)
  default: break
  }
}
listener.start(queue: .main)
dispatchMain()
`

func TestAppleNetworkListensOnNoClosedPortFromAStep(t *testing.T) {
	requireGitHub(t)
	t.Setenv("HOME", canonical(t, t.TempDir()))
	folder := canonical(t, t.TempDir())
	source, program, output := filepath.Join(folder, "main.swift"), filepath.Join(folder, "listen"), filepath.Join(folder, "output")
	if err := os.WriteFile(source, []byte(appleListener), 0o600); err != nil {
		t.Fatal(err)
	}
	if said, err := exec.Command("swiftc", source, "-o", program).CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v\n%s", err, said)
	}
	plane, free := freeService(t), freeService(t)
	local, _ := newLocal(t, Settings{ControlPlane: "http://" + plane.at("127.0.0.1"), Sandbox: Sandbox{Enabled: true, Write: []string{folder}}})
	for port, want := range map[string]string{free.port: "ready", plane.port: "Operation not permitted"} {
		request := sandboxedRequest(quote(program) + " " + port + " > " + quote(output) + " 2>&1")
		request.JobID = checkJob
		result := local.Execute(t.Context(), request)
		if got, _ := os.ReadFile(output); !strings.Contains(string(got), want) {
			t.Errorf("a step listens on port %s: %q, want %q in it: %+v", port, got, want, result)
		}
	}
}

func TestSandboxCheckHelper(t *testing.T) {
	if os.Getenv("TSUNE_SANDBOX_CHECK_HELPER") == "" {
		t.Skip("helper process")
	}
	_, err := NewLocal(Settings{DataDirectory: t.TempDir(), Sandbox: Sandbox{Enabled: true}}, io.Discard)
	if err == nil {
		os.Stdout.WriteString("started")
		os.Exit(0)
	}
	os.Stdout.WriteString(err.Error())
	os.Exit(3)
}

func TestSandboxRefusesToStartInsideAnotherSandbox(t *testing.T) {
	// Anything but (allow default) alone stops Seatbelt applying a second profile.
	outer := `(version 1)(allow default)(deny file-write* (literal "/private/var/empty/tsune"))`
	command := exec.Command(sandbox.SandboxExec, "-p", outer, os.Args[0], "-test.run=^TestSandboxCheckHelper$")
	command.Env = append(os.Environ(), "TSUNE_SANDBOX_CHECK_HELPER=1")
	output, err := command.Output()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 {
		t.Fatalf("the runner started inside a sandbox: %v\n%s", err, output)
	}
	for _, want := range []string{"sandbox: /usr/bin/sandbox-exec cannot apply a profile", "Operation not permitted", "do not nest", "sandbox.enabled: false"} {
		if !strings.Contains(string(output), want) {
			t.Fatalf("message %q lacks %q", output, want)
		}
	}
}

func TestNoStepListensWhereTheSSHAgentWillListen(t *testing.T) {
	for _, test := range []struct{ name, made, script string }{
		{"the folder is there", agentFolder, listenAt + `"$socket"`},
		{"a new folder", "tmp", `mkdir "$folder" && ` + listenAt + `"$socket"`},
		{"a moved folder", "tmp", `mkdir "$other/own" && ` + listenAt + `"$other/own/Listeners" && mv "$other/own" "$folder"`},
		{"a link to a folder", "tmp", `mkdir "$other/own" && ` + listenAt + `"$other/own/Listeners" && ln -s "$other/own" "$folder"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := newProtectedHome(t)
			if err := os.MkdirAll(p.path(test.made), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SSH_AUTH_SOCK", p.path(agentSocket))
			s := p.start(t, p.settings(Sandbox{Write: []string{p.path("tmp"), p.other(t)}}))
			s.mustSucceed(t, p.withAgentPaths(test.script))
			if _, err := os.Stat(p.path(agentSocket)); !os.IsNotExist(err) {
				t.Errorf("a step made a socket where the SSH agent listens: %v", err)
			}
		})
	}
}

func TestNoStepChangesTheLinkThatNamesTheSSHAgent(t *testing.T) {
	for name, script := range map[string]string{
		"replace": `ln -sfn "$other/mine" "$tmp/to-agent"`,
		"move":    `mv "$tmp/to-agent" "$other/moved"`,
	} {
		t.Run(name, func(t *testing.T) {
			p := newProtectedHome(t)
			link := p.link(t, p.agent(t), "tmp/to-agent")
			t.Setenv("SSH_AUTH_SOCK", link)
			s := p.start(t, p.settings(Sandbox{Write: []string{p.path("tmp"), p.other(t)}}))
			s.mustSucceed(t, p.withAgentPaths(script))
			if target, err := os.Readlink(link); err != nil || target != p.path(agentSocket) {
				t.Errorf("the link names %q, %v", target, err)
			}
		})
	}
}
