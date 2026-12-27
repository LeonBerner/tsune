//go:build unix

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The runner of another version would send another word.
const handoverVersion = "tsune-listeners-1"

const handoverTimeout = 10 * time.Second

type handover struct {
	runner *net.UnixConn
	helper *os.File
}

func newHandover() (*handover, error) {
	syscall.ForkLock.RLock()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(pair[0])
		unix.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("make a socket pair: %w", err)
	}
	own := os.NewFile(uintptr(pair[0]), "handover")
	defer own.Close()
	helper := os.NewFile(uintptr(pair[1]), "handover")
	conn, err := net.FileConn(own)
	if err != nil {
		return nil, errors.Join(err, helper.Close())
	}
	return &handover{runner: conn.(*net.UnixConn), helper: helper}, nil
}

func (h *handover) close() {
	_ = h.runner.Close()
	_ = h.helper.Close()
}

// receive runs after the start of the sandbox. It reads one message and then closes both ends.
func (h *handover) receive(count int) ([]net.Listener, error) {
	// With this end open here, a helper that dies would not end the read.
	_ = h.helper.Close()
	defer h.runner.Close()
	if err := h.runner.SetReadDeadline(time.Now().Add(handoverTimeout)); err != nil {
		return nil, err
	}
	word, control := make([]byte, 64), make([]byte, unix.CmsgSpace(4*(count+1)))
	size, controlSize, flags, _, err := h.runner.ReadMsgUnix(word, control)
	files, parseErr := receivedFiles(control[:max(controlSize, 0)])
	defer func() {
		for _, file := range files {
			_ = file.Close()
		}
	}()
	switch {
	case errors.Is(err, io.EOF):
		return nil, errors.New("the helper ended before it handed over a listener")
	case err != nil:
		return nil, err
	case parseErr != nil:
		return nil, parseErr
	case string(word[:size]) != handoverVersion:
		return nil, errors.New("the helper is of another version, so start the runner again")
	case flags&unix.MSG_CTRUNC != 0 || len(files) != count:
		return nil, fmt.Errorf("the helper sent %d files, not %d", len(files), count)
	}
	var listeners []net.Listener
	for _, file := range files {
		listener, err := listenerOf(file)
		if err != nil {
			for _, each := range listeners {
				_ = each.Close()
			}
			return nil, err
		}
		listeners = append(listeners, listener)
	}
	return listeners, nil
}

func receivedFiles(control []byte) ([]*os.File, error) {
	messages, err := unix.ParseSocketControlMessage(control)
	if err != nil {
		return nil, err
	}
	var files []*os.File
	for _, message := range messages {
		numbers, err := unix.ParseUnixRights(&message)
		if err != nil {
			return files, err
		}
		for _, number := range numbers {
			unix.CloseOnExec(number)
			files = append(files, os.NewFile(uintptr(number), "listener"))
		}
	}
	return files, nil
}

func listenerOf(file *os.File) (net.Listener, error) {
	listens, err := unix.GetsockoptInt(int(file.Fd()), unix.SOL_SOCKET, unix.SO_ACCEPTCONN)
	if err != nil {
		return nil, err
	}
	listener, err := net.FileListener(file)
	if err != nil {
		return nil, err
	}
	if _, tcp := listener.(*net.TCPListener); !tcp || listens == 0 {
		return nil, errors.Join(errors.New("the helper sent a file that is no TCP listener"), listener.Close())
	}
	return listener, nil
}

// becomeStep is the helper. It runs in the sandbox as the user of the step, and returns only on an error.
func becomeStep(number int, addresses, command []string) error {
	unix.CloseOnExec(number)
	var files []*os.File
	var numbers []int
	for _, address := range addresses {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return err
		}
		file, err := listener.(*net.TCPListener).File()
		if err != nil {
			return err
		}
		files, numbers = append(files, file), append(numbers, int(file.Fd()))
	}
	err := unix.Sendmsg(number, []byte(handoverVersion), unix.UnixRights(numbers...), nil, 0)
	runtime.KeepAlive(files)
	if err != nil {
		return fmt.Errorf("hand the listeners to the runner: %w", err)
	}
	program, err := exec.LookPath(command[0])
	if err != nil {
		return err
	}
	return fmt.Errorf("%s: %w", strings.Join(command, " "), syscall.Exec(program, command, os.Environ()))
}
