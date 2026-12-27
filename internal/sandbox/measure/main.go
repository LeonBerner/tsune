//go:build unix

// Command measure tries, on Linux, a step with a network of its own. It is a trial, not a part of Tsune.
package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	loopback = "127.0.0.1:0"
	starts   = 50
	limit    = 40 * time.Second
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "helper" {
		number, err := strconv.Atoi(os.Args[2])
		if err == nil {
			err = becomeStep(number, strings.Split(os.Args[3], ","), os.Args[4:])
		}
		fmt.Fprintln(os.Stderr, "tsune helper:", err)
		os.Exit(125)
	}
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		probe(os.Args[2:])
		return
	}
	name := flag.String("user", "", "start each step as this user")
	where := flag.String("where", "", "a text for the first column")
	java := flag.String("java", "", "a Java source file to run in a step")
	repository := flag.String("repository", "", "a repository for the times of git")
	tsune := flag.String("tsune", "", "the real tsune, for the time that it needs to start")
	bwrap := flag.String("bwrap", "bwrap", "the bwrap to try")
	flag.Parse()

	m := &measurement{where: *where, java: *java, repository: *repository, tsune: *tsune, bwrap: *bwrap}
	var err error
	if m.program, err = os.Executable(); err == nil && *name != "" {
		m.user, err = credential(*name)
		m.where = cmp.Or(m.where, "step user "+*name)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch flag.Arg(0) {
	case "trial":
		m.trial()
	case "start":
		m.start()
	case "network":
		m.network()
	case "times":
		m.times()
	default:
		fmt.Fprintln(os.Stderr, "usage: measure [flags] trial|start|network|times")
		os.Exit(2)
	}
}

func credential(name string) (*syscall.Credential, error) {
	account, err := user.Lookup(name)
	if err != nil {
		return nil, err
	}
	uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(account.Gid, 10, 32)
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}, errors.Join(uidErr, gidErr)
}

type measurement struct {
	program, where, java, repository, tsune, bwrap string
	user                                           *syscall.Credential
}

func (m *measurement) row(question, answer, detail string) {
	clean := func(text string) string {
		text = strings.ReplaceAll(strings.TrimSpace(text), "\n", " / ")
		return strings.ReplaceAll(strings.ReplaceAll(text, "|", `\|`), "\t", " ")
	}
	if m.where != "" {
		question = m.where + ": " + question
	}
	fmt.Printf("| %s | %s | %s |\n", clean(question), clean(answer), clean(detail))
}

func yes(is bool) string {
	if is {
		return "yes"
	}
	return "**no**"
}

type run struct {
	shared bool
	// Each address is one that the helper opens in the network of the step.
	addresses []string
	files     []*os.File
	command   []string
	// serve gets the listeners in the order of addresses.
	serve func([]net.Listener)
}

type ended struct {
	stdout, stderr string
	code           int
	took           time.Duration
	handover       error
	err            error
}

func (e ended) why() string {
	var parts []string
	if e.handover != nil {
		parts = append(parts, "runner: "+e.handover.Error())
	}
	return strings.Join(append(parts, fmt.Sprintf("exit code %d", e.code), e.stderr), "; ")
}

func (m *measurement) sandboxed(r run) (e ended) {
	args := []string{"--unshare-all"}
	if r.shared {
		args = append(args, "--share-net")
	}
	args = append(args, "--cap-drop", "ALL", "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp")
	// A step of Tsune sees nothing of /run but the file with the addresses of the resolver.
	if _, err := os.Stat("/run"); err == nil {
		args = append(args, "--tmpfs", "/run")
		if resolver, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil && strings.HasPrefix(resolver, "/run/") {
			args = append(args, "--ro-bind", resolver, resolver)
		}
	}
	args = append(args, "--remount-ro", "/", "--")
	var hands *handover
	if len(r.addresses) > 0 {
		var err error
		if hands, err = newHandover(); err != nil {
			return ended{err: err, code: -1}
		}
		defer hands.close()
		// The files that a step gets already keep their numbers.
		r.files = append(slices.Clone(r.files), hands.helper)
		args = append(args, m.program, "helper", strconv.Itoa(2+len(r.files)), strings.Join(r.addresses, ","))
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := exec.CommandContext(ctx, m.bwrap, append(args, r.command...)...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr, command.ExtraFiles = &stdout, &stderr, r.files
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: m.user}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = time.Second
	began := time.Now()
	if err := command.Start(); err != nil {
		return ended{err: err, stderr: err.Error(), code: -1}
	}
	var listeners []net.Listener
	if hands != nil {
		listeners, e.handover = hands.receive(len(r.addresses))
		if e.handover == nil && r.serve != nil {
			r.serve(listeners)
		}
	}
	e.err = command.Wait()
	e.took = time.Since(began)
	for _, listener := range listeners {
		_ = listener.Close()
	}
	e.stdout, e.stderr, e.code = stdout.String(), strings.TrimSpace(stderr.String()), command.ProcessState.ExitCode()
	return e
}

// hostPort holds a port on the host, as the proxy of a runner does.
func hostPort(text string) (net.Listener, error) {
	listener, err := net.Listen("tcp", loopback)
	if err == nil {
		go greet(listener, text)
	}
	return listener, err
}

func (m *measurement) trial() {
	proxy, err := hostPort("the proxy on the host")
	if err != nil {
		m.row("trial", "**no**", err.Error())
		return
	}
	defer proxy.Close()
	address := proxy.Addr().String()
	today := m.sandboxed(run{shared: true, command: []string{"true"}})
	m.row("the sandbox of today, with `--share-net`", yes(today.code == 0), today.why())
	empty := m.sandboxed(run{command: []string{"true"}})
	m.row("an empty network, no helper", yes(empty.code == 0), empty.why())
	e := m.sandboxed(m.toProxy(address, m.program, "probe", "tcp="+address))
	m.row("the trial: the step reaches the runner through the helper", yes(strings.Contains(e.stdout, "the runner")), e.stdout+" "+e.why())
}

func (m *measurement) toProxy(address string, command ...string) run {
	return run{addresses: []string{address}, command: command, serve: func(all []net.Listener) { go greet(all[0], "the runner") }}
}

func (m *measurement) start() {
	m.trial()
	proxy, err := hostPort("the proxy on the host")
	if err != nil {
		m.row("start", "**no**", err.Error())
		return
	}
	defer proxy.Close()
	address := proxy.Addr().String()

	list := []string{"ls", "-l", "/proc/self/fd"}
	e := m.sandboxed(m.toProxy(address, list...))
	m.row("the files of the helper are closed before the step runs", yes(openFiles(e.stdout) != "" && !strings.Contains(e.stdout, "socket:")), openFiles(e.stdout)+"; "+e.why())

	reader, writer, err := os.Pipe()
	if err != nil {
		m.row("a merge step keeps its file 3", "**no**", err.Error())
	} else {
		r := m.toProxy(address, "sh", "-c", "ls -l /proc/self/fd; echo from-the-step >&3")
		r.files = []*os.File{writer}
		e = m.sandboxed(r)
		_ = writer.Close()
		body := make([]byte, 64)
		_ = reader.SetReadDeadline(time.Now().Add(tryTimeout))
		size, _ := reader.Read(body)
		_ = reader.Close()
		m.row("a merge step keeps its file 3, and only that", yes(string(body[:size]) == "from-the-step\n" && openFiles(e.stdout) != "" && !strings.Contains(e.stdout, "socket:")), openFiles(e.stdout)+"; "+e.why())
	}

	e = m.sandboxed(m.toProxy(address, "sh", "-c", "exit 7"))
	m.row("the exit code of the step stays", yes(e.code == 7), e.why())

	e = m.sandboxed(run{addresses: []string{address, address}, command: []string{"echo", "the step ran"}})
	m.row("if the helper fails, the step never runs", yes(e.handover != nil && e.code != 0 && e.stdout == ""), e.stdout+" "+e.why())

	results := make(chan ended, 2)
	for range 2 {
		go func() {
			results <- m.sandboxed(m.toProxy(address, "sh", "-c", `sleep 1; exec "$@"`, "sh", m.program, "probe", "tcp="+address))
		}()
	}
	first, second := <-results, <-results
	m.row("two steps at once use the same port", yes(strings.Contains(first.stdout, "the runner") && strings.Contains(second.stdout, "the runner")), first.stdout+" "+second.stdout+" "+first.why()+"; "+second.why())
}

func openFiles(listed string) string {
	var found []string
	for line := range strings.Lines(listed) {
		if _, link, ok := strings.Cut(strings.TrimSpace(line), " -> "); ok {
			fields := strings.Fields(strings.TrimSuffix(strings.TrimSpace(line), " -> "+link))
			found = append(found, fields[len(fields)-1]+"="+link)
		}
	}
	return strings.Join(found, ", ")
}

func (m *measurement) network() {
	proxy, err := hostPort("the proxy on the host")
	service, serviceErr := hostPort("a service of the host")
	opened, openedErr := hostPort("the service in sandbox.reach")
	name := fmt.Sprintf("@tsune-measure-%d", os.Getpid())
	abstract, abstractErr := net.Listen("unix", name)
	if err := errors.Join(err, serviceErr, openedErr, abstractErr); err != nil {
		m.row("network", "**no**", err.Error())
		return
	}
	for _, each := range []net.Listener{proxy, service, opened, abstract} {
		defer each.Close()
	}
	go greet(abstract, "the abstract socket of the host")
	address, reached := proxy.Addr().String(), opened.Addr().String()
	host := []string{"tcp=" + service.Addr().String(), "unix=" + name}
	inside := []string{"tcp=" + reached, "own=127.0.0.1:0", "own=[::1]:0", "listen=[::]:0", "listen=127.0.0.1:80", "tcp=192.0.2.1:80", "udp=192.0.2.1:53", "tcp=[2001:db8::1]:80", "name=tsune-measure.invalid"}

	today := m.sandboxed(run{shared: true, command: slices.Concat([]string{m.program, "probe"}, host)})
	own := m.sandboxed(run{
		addresses: []string{address, reached}, command: slices.Concat([]string{m.program, "probe"}, host, inside),
		serve: func(all []net.Listener) {
			go greet(all[0], "the runner")
			go relay(all[1], reached)
		},
	})
	before, after := answers(today.stdout), answers(own.stdout)
	for _, each := range host {
		m.row("today, with `--share-net`: "+each, cmp.Or(before[each], today.why()), "the control: a yes here proves that the next row means something")
		m.row("own network: "+each, cmp.Or(after[each], own.why()), "wanted: no")
	}
	wanted := map[string]string{
		"tcp=" + reached: "wanted: yes, `sandbox.reach` without a proxy", "own=127.0.0.1:0": "wanted: yes", "own=[::1]:0": "wanted: yes", "listen=[::]:0": "wanted: yes",
		"listen=127.0.0.1:80": "a no confirms the limit of 1024",
	}
	for _, each := range inside {
		m.row("own network: "+each, cmp.Or(after[each], own.why()), cmp.Or(wanted[each], "wanted: no"))
	}
	low := m.sandboxed(run{addresses: []string{"127.0.0.1:80"}, command: []string{"echo", "the step ran"}})
	m.row("the helper opens a port below 1024", yes(low.handover == nil && low.code == 0), low.why())

	if m.java != "" {
		e := m.sandboxed(m.toProxy(address, "java", "-Djava.io.tmpdir=/tmp", m.java))
		m.row("Java reaches its own server", yes(e.code == 0), e.stdout+" "+e.why())
	}
}

func answers(output string) map[string]string {
	found := map[string]string{}
	for line := range strings.Lines(output) {
		question, answer, _ := strings.Cut(strings.TrimSpace(line), "\t")
		found[question] = answer
	}
	return found
}

func (m *measurement) times() {
	proxy, err := hostPort("the proxy on the host")
	if err != nil {
		m.row("times", "**no**", err.Error())
		return
	}
	defer proxy.Close()
	address := proxy.Addr().String()
	if m.tsune != "" {
		m.programs()
	}
	commands := map[string][]string{"`true`": {"true"}}
	if m.repository != "" {
		commands["`git rev-parse HEAD`"] = []string{"git", "-C", m.repository, "rev-parse", "HEAD"}
	}
	for name, command := range commands {
		kinds := []struct {
			name string
			run  run
		}{
			{"today", run{shared: true, command: command}},
			{"empty network, no helper", run{command: command}},
			{"empty network and helper", m.toProxy(address, command...)},
		}
		took := make([][]time.Duration, len(kinds))
		failed := make([]string, len(kinds))
		// One of each in turn, so that a slow moment of the machine hits all of them.
		for range starts {
			for index, kind := range kinds {
				e := m.sandboxed(kind.run)
				if e.code != 0 || e.handover != nil {
					failed[index] = e.why()
				}
				took[index] = append(took[index], e.took)
			}
		}
		for index, kind := range kinds {
			slices.Sort(took[index])
			median := took[index][starts/2]
			m.row(fmt.Sprintf("time of %s, %s", name, kind.name), milliseconds(median),
				fmt.Sprintf("median of %d starts; 9 of 10 are below %s; %s more than today; %s", starts, milliseconds(took[index][starts*9/10]),
					milliseconds(median-took[0][starts/2]), cmp.Or(failed[index], "no failure")))
		}
	}
}

// programs shows how much a helper inside the real tsune costs beside the small one of this trial.
func (m *measurement) programs() {
	for name, command := range map[string][]string{"this trial program": {m.program, "probe"}, "the real `tsune`": {m.tsune, "--version"}} {
		var took []time.Duration
		var failed error
		for range starts {
			began := time.Now()
			if err := exec.Command(command[0], command[1:]...).Run(); err != nil {
				failed = err
			}
			took = append(took, time.Since(began))
		}
		slices.Sort(took)
		m.row("time of a start without a sandbox, "+name, milliseconds(took[starts/2]), fmt.Sprintf("median of %d; error: %v", starts, failed))
	}
}

func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000)
}
