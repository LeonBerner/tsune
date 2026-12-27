//go:build unix

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const tryTimeout = 3 * time.Second

// probe runs as the step. Each argument is a way and a target, such as tcp=127.0.0.1:5432.
func probe(tries []string) {
	for _, each := range tries {
		way, target, _ := strings.Cut(each, "=")
		answer, err := try(way, target)
		if err != nil {
			answer = "no: " + err.Error()
		}
		fmt.Printf("%s\t%s\n", each, strings.ReplaceAll(answer, "\n", " "))
	}
}

func try(way, target string) (string, error) {
	switch way {
	case "tcp", "unix":
		conn, err := net.DialTimeout(way, target, tryTimeout)
		if err != nil {
			return "", err
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(tryTimeout))
		body, err := io.ReadAll(conn)
		return "yes: " + string(body), err
	case "udp":
		conn, err := net.Dial("udp", target)
		if err != nil {
			return "", err
		}
		defer conn.Close()
		_, err = conn.Write([]byte("x"))
		return "yes: sent", err
	case "listen":
		listener, err := net.Listen("tcp", target)
		if err != nil {
			return "", err
		}
		return "yes", listener.Close()
	case "own":
		listener, err := net.Listen("tcp", target)
		if err != nil {
			return "", err
		}
		defer listener.Close()
		go greet(listener, "own server")
		return try("tcp", listener.Addr().String())
	case "name":
		ctx, cancel := context.WithTimeout(context.Background(), tryTimeout)
		defer cancel()
		found, err := net.DefaultResolver.LookupHost(ctx, target)
		return "yes: " + strings.Join(found, " "), err
	}
	return "", fmt.Errorf("no way %q", way)
}

func greet(listener net.Listener, text string) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_, _ = io.WriteString(conn, text)
		_ = conn.Close()
	}
}

// relay carries each connection to one fixed address of the host.
func relay(listener net.Listener, address string) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			service, err := net.DialTimeout("tcp", address, tryTimeout)
			if err != nil {
				return
			}
			defer service.Close()
			go func() { _, _ = io.Copy(service, conn) }()
			_, _ = io.Copy(conn, service)
		}()
	}
}
