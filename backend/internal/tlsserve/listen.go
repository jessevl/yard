// @file listen.go
// @description A second HTTP server, over TLS with Yard's own certificate, for the handler PocketBase builds.
// Used by: internal/server.
//
// PocketBase's serve command runs one server. Yard needs two: 127.0.0.1:7080 for the proxy, which
// PocketBase runs, and :7443 for first run and recovery, which this runs with the same handler.
package tlsserve

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

// Server is a running HTTPS listener.
type Server struct {
	srv    *http.Server
	ln     net.Listener
	cancel context.CancelFunc
	done   chan struct{}
}

// Listen binds addr and serves handler over TLS with cert until Shutdown. Binding happens before it returns, so a
// port that is taken fails start-up instead of failing silently later. errorLog receives TLS handshake noise (every
// browser that hasn't accepted the certificate yet), which is not worth more than a debug line.
func Listen(addr string, handler http.Handler, cert tls.Certificate, errorLog *log.Logger) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}
	// Long-lived requests (SSE, log streams) end when the server shuts down, as they do on PocketBase's own server.
	ctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler: handler,
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		},
		// The same limits as PocketBase's server, so both listeners behave alike for uploads and downloads.
		ReadHeaderTimeout: time.Minute,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      5 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          errorLog,
	}
	s := &Server{srv: srv, ln: ln, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) && errorLog != nil {
			errorLog.Printf("https server on %s stopped: %v", addr, err)
		}
	}()
	return s, nil
}

// Addr is the bound address (useful when addr asked for port 0).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Shutdown stops accepting, cancels open requests and waits for them up to ctx's deadline.
func (s *Server) Shutdown(ctx context.Context) error {
	s.cancel()
	err := s.srv.Shutdown(ctx)
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	if err != nil {
		return fmt.Errorf("https shutdown: %w", err)
	}
	return nil
}
