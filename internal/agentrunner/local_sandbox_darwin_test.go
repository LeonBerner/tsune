package agentrunner

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	request := sandboxedRequest("curl -sS -m 5 --noproxy '*' http://" + outside + " || true; cat " + quote(secret) + " || exit 1")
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

const findNames = `import ctypes, json, os, socket, sys, threading, time
ways = {
    "getaddrinfo": lambda name: [found[4][0] for found in socket.getaddrinfo(name, None)],
    "gethostbyname": lambda name: socket.gethostbyname_ex(name)[2],
}
answers = [{"Name": name, "Way": way, "Said": "no answer in 25 seconds"} for name in sys.argv[1:] for way in ways]
def ask(answer):
    start = time.time()
    try:
        answer["Addresses"], answer["Said"] = sorted(set(ways[answer["Way"]](answer["Name"]))), "found"
    except OSError as error:
        answer["Said"] = str(error)
    answer["Seconds"] = round(time.time() - start, 2)
asked = [threading.Thread(target=ask, args=(answer,), daemon=True) for answer in answers]
for each in asked:
    each.start()
limit = time.time() + 25
for each in asked:
    each.join(max(0, limit - time.time()))
library, port = ctypes.CDLL(None), ctypes.c_uint()
bootstrap = ctypes.c_uint.in_dll(library, "bootstrap_port")
service = library.bootstrap_look_up(bootstrap, b"com.apple.dnssd.service", ctypes.byref(port)) == 0
print(json.dumps({"Service": service, "Answers": answers}), flush=True)
os._exit(0)
`

type lookups struct {
	Service bool
	Answers []struct {
		Name, Way, Said string
		Addresses       []string
		Seconds         float64
	}
}

func readLookups(t *testing.T, who string, output []byte) lookups {
	t.Helper()
	var found lookups
	if err := json.Unmarshal(output, &found); err != nil {
		t.Fatalf("%s: %v: %q", who, err, output)
	}
	for _, answer := range found.Answers {
		t.Logf("%s: %s of %s: %s %v in %.2fs", who, answer.Way, answer.Name, answer.Said, answer.Addresses, answer.Seconds)
	}
	return found
}

func (l lookups) finds(name string) bool {
	for _, answer := range l.Answers {
		if answer.Name == name && len(answer.Addresses) > 0 {
			return true
		}
	}
	return false
}

func TestASandboxedStepLooksUpNoNameWithoutTheProxy(t *testing.T) {
	name, err := exec.Command("/usr/sbin/scutil", "--get", "LocalHostName").Output()
	if err != nil {
		t.Skipf("this machine has no name in its own network: %v", err)
	}
	const internet = "example.com"
	own := strings.TrimSpace(string(name)) + ".local"
	names := []string{own}
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		names = append(names, internet, "tsune-test.invalid", "tsune-test-nobody.local")
	}
	output, err := exec.Command("/usr/bin/python3", append([]string{"-c", findNames}, names...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	usual := readLookups(t, "without the sandbox", output)
	if !usual.Service || slices.Contains(names, internet) && !usual.finds(internet) {
		t.Fatal("without the sandbox, a program finds no names, so this test proves nothing")
	}

	s := newSandboxedRunner(t, Sandbox{}, "")
	path := filepath.Join(s.output, "names")
	command := "/usr/bin/python3 -c " + quote(findNames)
	for _, name := range names {
		command += " " + quote(name)
	}
	request := sandboxedRequest(command + " > " + quote(path) + "; exit 1")
	result := s.local.Execute(t.Context(), request)
	if output, err = os.ReadFile(path); err != nil {
		t.Fatalf("%v: %+v", err, result)
	}
	step := readLookups(t, "a step", output)
	t.Logf("a step was denied:\n%s", s.recordedStderr(t, request.RunID))
	if step.Service {
		t.Error("a step reaches the service that looks up names")
	}
	for _, answer := range step.Answers {
		for _, address := range answer.Addresses {
			if answer.Name != own || !belongsToThisMachine(t, address) {
				t.Errorf("a step finds %s at %s with %s", answer.Name, address, answer.Way)
			}
		}
	}
	if step.finds(own) && !t.Failed() {
		t.Log("a step finds only the name of this machine, and only at addresses of this machine")
	}
	var found []string
	for _, name := range names {
		if step.finds(name) {
			found = append(found, name)
		}
	}
	if len(found) > 0 {
		logWhichServiceFinds(t, found)
	}
}

func belongsToThisMachine(t *testing.T, address string) bool {
	t.Helper()
	all, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := strings.Cut(address, "%")
	return slices.ContainsFunc(all, func(each net.Addr) bool {
		network, ok := each.(*net.IPNet)
		return ok && network.IP.Equal(net.ParseIP(host))
	})
}

func logWhichServiceFinds(t *testing.T, names []string) {
	t.Helper()
	box, err := sandbox.New(sandbox.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	folder := canonical(t, t.TempDir())
	policy, environment, err := box.Prepare(folder, nil, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	args := policy.Wrap(append([]string{"/usr/bin/python3", "-c", findNames}, names...))
	profile := slices.Index(args, "-p") + 1
	services := regexp.MustCompile(`\(global-name "[^"]+"\)`).FindAllString(args[profile], -1)
	allClosed := "\n(deny mach-lookup " + strings.Join(services, " ") + ")"
	changes := map[string]string{
		"no change":           "",
		"each service closed": allClosed,
		"the resolver closed": `(deny network-outbound (literal "/private/var/run/mDNSResponder"))`,
	}
	for _, service := range services {
		changes["closed: "+service] = "\n(deny mach-lookup " + service + ")"
		changes["the only service open: "+service] = allClosed + "\n(allow mach-lookup " + service + ")"
	}
	var looks sync.WaitGroup
	for change, rule := range changes {
		looks.Go(func() {
			changed := slices.Clone(args)
			changed[profile] += rule
			command := exec.Command(changed[0], changed[1:]...)
			command.Dir, command.Env = folder, environment
			output, err := command.CombinedOutput()
			var found lookups
			if json.Unmarshal(output, &found) != nil {
				t.Logf("%s: %v: %s", change, err, output)
				return
			}
			t.Logf("%s: a step finds %q", change, slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !found.finds(name) }))
		})
	}
	looks.Wait()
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
