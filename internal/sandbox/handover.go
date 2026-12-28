package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// Change this word with what the two sides say, because an update can replace the program of a running runner.
	becomeWord     = "become-step"
	portsTaken     = "taken"
	exitNotStarted = 125
	lastBytesLimit = 2 * time.Second
	// oneSidedLimit is how long a step can go on to send to a service that sends nothing more.
	oneSidedLimit = 10 * time.Second
	// maxConnections keeps one command from using up the open files of the runner, and no usual build reaches it.
	maxConnections = 256
)

var becomesStep bool

// BecomeStep lets this program start steps that have a network of their own. Call it first in main, with
// os.Args. In the process that opens the ports of a step, it does not return.
func BecomeStep(arguments []string) {
	becomesStep = true
	if len(arguments) < 2 || arguments[1] != becomeWord {
		return
	}
	err := errors.New("arguments are missing")
	if len(arguments) > 4 {
		err = openThenStart(arguments[2], strings.Split(arguments[3], ","), arguments[4:])
	}
	fmt.Fprintln(os.Stderr, "tsune: sandbox: the command did not start:", err)
	os.Exit(exitNotStarted)
}

func openThenStart(socket string, ports, command []string) error {
	number, err := strconv.Atoi(socket)
	if err != nil {
		return err
	}
	inherited := os.NewFile(uintptr(number), "hand-over")
	conn, err := net.FileConn(inherited)
	_ = inherited.Close()
	if err != nil {
		return fmt.Errorf("the runner gave no socket: %w", err)
	}
	runner, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New("the runner gave a socket of another kind")
	}
	var files []*os.File
	var numbers []int
	for _, port := range ports {
		// This network has only loopback addresses.
		listener, err := net.Listen("tcp", ":"+port)
		if err != nil {
			return err
		}
		file, err := listener.(*net.TCPListener).File()
		if err != nil {
			return err
		}
		files, numbers = append(files, file), append(numbers, int(file.Fd()))
	}
	_, _, err = runner.WriteMsgUnix([]byte{0}, syscall.UnixRights(numbers...), nil)
	for _, file := range files {
		_ = file.Close()
	}
	if err != nil {
		return fmt.Errorf("pass the ports to the runner: %w", err)
	}
	answer := make([]byte, 1024)
	size, err := runner.Read(answer)
	if err != nil {
		return fmt.Errorf("the runner did not take the ports: %w", err)
	}
	if said := string(answer[:size]); said != portsTaken {
		return fmt.Errorf("the runner did not take the ports: %s", said)
	}
	program, err := exec.LookPath(command[0])
	if err != nil {
		return err
	}
	return fmt.Errorf("%s: %w", program, syscall.Exec(program, command, os.Environ()))
}

// handOver carries what a step sends to a port in its own network to the same port of this machine.
type handOver struct {
	ports []uint16
	// proxy is the one of the ports where another program must never answer.
	proxy  uint16
	runner *net.UnixConn
	step   *os.File

	listeners []*net.TCPListener
	// places has an entry for each open connection. When it is full, the next connection waits.
	places    chan struct{}
	closing   chan struct{}
	received  sync.WaitGroup
	accepting sync.WaitGroup
	sending   sync.WaitGroup
	carrying  sync.WaitGroup
	ctx       context.Context
	end       context.CancelFunc
}

// openPorts returns a command that opens the ports, waits until the runner has them, and becomes the given command.
func openPorts(program string, network Network, command []string, files []*os.File) (wrapped []string, inherited []*os.File, cleanup func(), err error) {
	if !becomesStep {
		return nil, nil, nil, errors.New("sandbox: this program does not call sandbox.BecomeStep, so it cannot start a step in a network of its own")
	}
	runner, step, err := socketPair()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("sandbox: open a socket for the ports of a step: %w", err)
	}
	ports := network.ports()
	h := &handOver{ports: ports, proxy: network.Proxy, runner: runner, step: step, places: make(chan struct{}, maxConnections), closing: make(chan struct{})}
	h.ctx, h.end = context.WithCancel(context.Background())
	h.received.Go(h.receive)
	var list []string
	for _, port := range ports {
		list = append(list, strconv.Itoa(int(port)))
	}
	inherited = append(files[:len(files):len(files)], step)
	const firstFile = 3
	number := strconv.Itoa(firstFile + len(files))
	return append([]string{program, becomeWord, number, strings.Join(list, ",")}, command...), inherited, h.close, nil
}

func socketPair() (runner *net.UnixConn, step *os.File, err error) {
	syscall.ForkLock.RLock()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(pair[0])
		syscall.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	own, step := os.NewFile(uintptr(pair[0]), "hand-over"), os.NewFile(uintptr(pair[1]), "hand-over")
	defer own.Close()
	conn, err := net.FileConn(own)
	if err != nil {
		return nil, nil, errors.Join(err, step.Close())
	}
	return conn.(*net.UnixConn), step, nil
}

func (h *handOver) receive() {
	if err := h.takeListeners(); err != nil {
		_, _ = h.runner.Write([]byte(err.Error()))
		return
	}
	for index, listener := range h.listeners {
		h.accepting.Go(func() { h.accept(listener, h.ports[index]) })
	}
	_, _ = h.runner.Write([]byte(portsTaken))
}

func (h *handOver) takeListeners() error {
	word, control := make([]byte, 1), make([]byte, syscall.CmsgSpace(4*len(h.ports)))
	_, size, _, _, err := h.runner.ReadMsgUnix(word, control)
	if err != nil {
		return err
	}
	messages, err := syscall.ParseSocketControlMessage(control[:size])
	if err != nil {
		return err
	}
	var files []*os.File
	defer func() {
		for _, file := range files {
			_ = file.Close()
		}
	}()
	for _, message := range messages {
		numbers, err := syscall.ParseUnixRights(&message)
		if err != nil {
			return err
		}
		for _, number := range numbers {
			files = append(files, os.NewFile(uintptr(number), "listener"))
		}
	}
	if len(files) != len(h.ports) {
		return fmt.Errorf("the step opened %d ports, not %d", len(files), len(h.ports))
	}
	for _, file := range files {
		listener, err := tcpListener(file)
		if err != nil {
			return err
		}
		h.listeners = append(h.listeners, listener)
	}
	return nil
}

// tcpListener looks at the socket first, because Go panics when it closes a Unix listener without an address.
func tcpListener(file *os.File) (*net.TCPListener, error) {
	address, err := syscall.Getsockname(int(file.Fd()))
	if err != nil {
		return nil, err
	}
	switch address.(type) {
	case *syscall.SockaddrInet4, *syscall.SockaddrInet6:
	default:
		return nil, errors.New("the step gave a socket that is not TCP")
	}
	listener, err := net.FileListener(file)
	if err != nil {
		return nil, err
	}
	return listener.(*net.TCPListener), nil
}

func (h *handOver) accept(listener *net.TCPListener, port uint16) {
	for {
		step, err := listener.AcceptTCP()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			// The runner has too many open files, for example.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		select {
		case h.places <- struct{}{}:
		case <-h.closing:
			_ = step.Close()
			return
		}
		h.sending.Add(1)
		h.carrying.Go(func() {
			h.carry(step, port)
			<-h.places
		})
	}
}

func (h *handOver) carry(step *net.TCPConn, port uint16) {
	defer step.Close()
	service, err := h.dial(step.LocalAddr(), port)
	if err != nil {
		h.sending.Done()
		return
	}
	defer service.Close()
	stop := context.AfterFunc(h.ctx, func() {
		_ = step.Close()
		_ = service.Close()
	})
	defer stop()
	var toService sync.WaitGroup
	toService.Go(func() {
		defer h.sending.Done()
		pass(service, step)
	})
	pass(step, service)
	// A client can keep its side open for good, although the service is gone.
	oneSided := time.AfterFunc(oneSidedLimit, func() { _ = step.Close() })
	defer oneSided.Stop()
	toService.Wait()
}

func pass(to, from *net.TCPConn) {
	if _, err := io.Copy(to, from); err != nil {
		_ = to.Close()
		_ = from.Close()
		return
	}
	_ = to.CloseWrite()
}

// dial also tries other addresses, because localhost can be ::1 for a step and 127.0.0.1 for the service. The
// proxy listens only on 127.0.0.1, and another program can have its port at another address.
func (h *handOver) dial(asked net.Addr, port uint16) (*net.TCPConn, error) {
	address, err := netip.ParseAddrPort(asked.String())
	if err != nil || !address.Addr().Unmap().IsLoopback() {
		return nil, fmt.Errorf("%s is not a loopback address", asked)
	}
	usual := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	hosts := []netip.Addr{usual}
	if port != h.proxy {
		hosts = []netip.Addr{address.Addr().Unmap(), usual, netip.IPv6Loopback()}
	}
	var failed error
	for _, host := range hosts {
		conn, err := (&net.Dialer{}).DialContext(h.ctx, "tcp", netip.AddrPortFrom(host, port).String())
		if err == nil {
			return conn.(*net.TCPConn), nil
		}
		failed = errors.Join(failed, err)
	}
	return nil, failed
}

// close runs after the command, so each connection already has all that the command sent.
func (h *handOver) close() {
	close(h.closing)
	_ = h.step.Close()
	_ = h.runner.Close()
	h.received.Wait()
	for _, listener := range h.listeners {
		_ = listener.Close()
	}
	h.accepting.Wait()
	sent := make(chan struct{})
	go func() {
		h.sending.Wait()
		close(sent)
	}()
	select {
	case <-sent:
	case <-time.After(lastBytesLimit):
	}
	h.end()
	h.carrying.Wait()
}
