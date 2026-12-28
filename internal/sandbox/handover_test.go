package sandbox

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestAProgramThatDoesNotBecomeAStepOpensNoPorts(t *testing.T) {
	defer func(before bool) { becomesStep = before }(becomesStep)
	becomesStep = false
	if wrapped, _, _, err := openPorts("/usr/bin/tsune", Network{Proxy: 4711}, []string{"true"}, nil); err == nil {
		t.Fatalf("the program would start itself again as %q", wrapped)
	}
}

func TestTheRunnerTakesOnlyTCPListenersFromAStep(t *testing.T) {
	runner, step, err := socketPair()
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	defer step.Close()
	socket, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(socket)
	if err := syscall.Sendmsg(int(step.Fd()), []byte{0}, syscall.UnixRights(socket), nil, 0); err != nil {
		t.Fatal(err)
	}
	h := &handOver{ports: []uint16{4711}, runner: runner}
	if err := h.takeListeners(); err == nil || len(h.listeners) != 0 {
		t.Fatalf("the runner took a Unix socket: %v", err)
	}
}

func TestAConnectionAboveTheLimitWaitsForAPlace(t *testing.T) {
	listen := func() (*net.TCPListener, uint16) {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return listener.(*net.TCPListener), uint16(listener.Addr().(*net.TCPAddr).Port)
	}
	service, port := listen()
	defer service.Close()
	go func() {
		for {
			conn, err := service.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	runner, step, err := socketPair()
	if err != nil {
		t.Fatal(err)
	}
	h := &handOver{proxy: port, runner: runner, step: step, places: make(chan struct{}, 1), closing: make(chan struct{})}
	h.ctx, h.end = context.WithCancel(t.Context())
	inStep, _ := listen()
	h.listeners = []*net.TCPListener{inStep}
	h.accepting.Go(func() { h.accept(inStep, port) })
	defer h.close()
	ask := func() net.Conn {
		conn, err := net.Dial("tcp4", inStep.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	answered := func(conn net.Conn, limit time.Duration) error {
		_ = conn.SetReadDeadline(time.Now().Add(limit))
		_, err := conn.Read(make([]byte, 1))
		return err
	}
	first := ask()
	if err := answered(first, 5*time.Second); err != nil {
		t.Fatalf("the first connection: %v", err)
	}
	second := ask()
	defer second.Close()
	if err := answered(second, 200*time.Millisecond); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the second connection got %v, want a wait", err)
	}
	_ = first.Close()
	if err := answered(second, 5*time.Second); err != nil {
		t.Fatalf("the second connection after the end of the first: %v", err)
	}
}
