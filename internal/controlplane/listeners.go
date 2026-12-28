package controlplane

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
)

// Listen opens address, and with holdLoopback also 127.0.0.1 beside a wildcard. Only a caller that must
// know the address before New needs it, and gives the result to WithListeners.
func Listen(address string, holdLoopback bool) ([]net.Listener, error) {
	first, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", address, err)
	}
	bound, ok := first.Addr().(*net.TCPAddr)
	if !holdLoopback || !ok || !bound.IP.IsUnspecified() {
		return []net.Listener{first}, nil
	}
	loopback := net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: bound.Port}
	second, err := net.Listen("tcp", loopback.String())
	if err != nil {
		first.Close()
		return nil, fmt.Errorf("listen on %s, which commands on this machine use: %w", loopback.String(), err)
	}
	return []net.Listener{first, second}, nil
}

// serving is one http.Server for people and one for the runner in this process.
type serving struct {
	servers   []*http.Server
	listeners []net.Listener
	ended     chan error
}

func (s *serving) start(server *http.Server, listeners []net.Listener) {
	s.servers = append(s.servers, server)
	s.listeners = append(s.listeners, listeners...)
	for _, listener := range listeners {
		go func() {
			if len(server.TLSConfig.Certificates) > 0 {
				s.ended <- server.ServeTLS(listener, "", "")
				return
			}
			s.ended <- server.Serve(listener)
		}()
	}
}

func (s *serving) shutdown(ctx context.Context) error {
	var err error
	for _, server := range s.servers {
		err = errors.Join(err, server.Shutdown(ctx))
	}
	for range s.listeners {
		if ended := <-s.ended; !errors.Is(ended, http.ErrServerClosed) {
			err = errors.Join(err, ended)
		}
	}
	return err
}

func (s *Server) serveListeners(people []net.Listener, role Role, certificates []tls.Certificate) *serving {
	running := &serving{ended: make(chan error, len(people)+1)}
	running.start(s.httpServer(s.Handler(role), certificates), people)
	if own := s.outside.ownRunner; own.listener != nil {
		running.start(s.httpServer(s.ownRunnerHandler(), nil), []net.Listener{own.listener})
	}
	return running
}

func (s *Server) httpServer(handler http.Handler, certificates []tls.Certificate) *http.Server {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		Protocols:         serverProtocols(),
		TLSConfig:         &tls.Config{Certificates: certificates},
	}
	// Shutdown waits for every handler, and a stream never ends on its own.
	server.RegisterOnShutdown(s.feed.close)
	return server
}

// A web page can reach this port through a name of its own, so the checks of the host and the origin
// stay.
func (s *Server) ownRunnerHandler() http.Handler {
	mux := http.NewServeMux()
	s.mountRunnerProtocol(mux)
	marked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ownAddressKey{}, true)))
	})
	return s.securityHeaders(loopbackHostOnly("", s.csrfMiddleware(marked)))
}

func closeAll(listeners []net.Listener) {
	for _, listener := range listeners {
		_ = listener.Close()
	}
}
