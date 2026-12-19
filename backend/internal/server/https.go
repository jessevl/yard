// @file https.go
// @description The :7443 listener with Yard's own certificate, and the start-up lines install.sh reads from stdout.
// Used by: internal/server.
//
// PocketBase serves 127.0.0.1:7080 for yard-proxy. A fresh box has no proxy yet, and a broken proxy must not lock
// people out, so Yard also serves the same handler on :7443 over TLS.
//
// PocketBase's logger writes only to its database outside dev mode, so nothing it logs reaches `docker logs`. The
// setup code and the certificate fingerprint are what people need from the logs on a fresh install, so they also go
// to stdout as key=value lines (setupCode=…, certSHA256=…) that install.sh can grep.
package server

import (
	"context"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/hook"

	"yard/internal/tlsserve"
)

// stdout receives the start-up lines; tests swap it for a buffer.
var stdout io.Writer = os.Stdout

// console logs to stdout in slog's text format, in every mode.
func console() *slog.Logger { return slog.New(slog.NewTextHandler(stdout, nil)) }

// announceSetupCode prints the setup code while Yard has no admin, so `docker logs yard` shows it.
func announceSetupCode(code string) {
	if code != "" {
		console().Warn("Yard is not set up yet. Open it in a browser and enter this setup code.", "setupCode", code)
	}
}

// startHTTPS serves handler on addr with the certificate in tlsDir (created on first start), and stops it when the
// app terminates. It returns the server so tests can reach it.
func startHTTPS(app core.App, addr, tlsDir string, handler http.Handler) (*tlsserve.Server, error) {
	cert, err := tlsserve.LoadOrCreate(tlsDir, tlsserve.LocalNames(), time.Now())
	if err != nil {
		return nil, err
	}
	if cert.Replaced != "" {
		console().Warn("Replaced Yard's HTTPS certificate; its fingerprint changed.", "reason", cert.Replaced)
	}
	srv, err := tlsserve.Listen(addr, handler, cert.TLS, log.New(handshakeLog{app}, "", 0))
	if err != nil {
		return nil, err
	}
	console().Info("Yard is listening over HTTPS with its own certificate.", "addr", srv.Addr(), "certSHA256", cert.Fingerprint)

	// Before PocketBase's own graceful shutdown (priority -9999), with the same one-second grace.
	app.OnTerminate().Bind(&hook.Handler[*core.TerminateEvent]{
		Id: "yardHTTPSShutdown",
		Func: func(te *core.TerminateEvent) error {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := srv.Shutdown(ctx); err != nil {
				app.Logger().Warn("HTTPS listener did not stop cleanly", "error", err)
			}
			return te.Next()
		},
		Priority: -9998,
	})
	return srv, nil
}

// handshakeLog turns the server's error log into debug lines: every browser that hasn't accepted the self-signed
// certificate yet produces a TLS handshake error, which is expected and not worth a warning.
type handshakeLog struct{ app core.App }

func (h handshakeLog) Write(p []byte) (int, error) {
	h.app.Logger().Debug("https server", "message", strings.TrimSpace(string(p)))
	return len(p), nil
}
