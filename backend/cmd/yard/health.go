// @file health.go
// @description `yard healthcheck`: the image's HEALTHCHECK probe, and the --http default for `yard serve`.
//
// The runtime image has no curl or wget, and the probe must follow YARD_HTTP_ADDR, so the binary probes itself.
package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/spf13/pflag"
)

// healthURL turns a listen address into a URL to probe: a wildcard or empty host is reached over loopback.
func healthURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = "127.0.0.1", "7080"
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/health"
}

// healthcheck returns nil when url answers 200 within a few seconds.
func healthcheck(url string) error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health: %s answered %s", url, resp.Status)
	}
	return nil
}

// setFlagDefault changes a flag's default before parsing, so --help shows it and an explicit flag still wins.
func setFlagDefault(f *pflag.Flag, value string) error {
	if f == nil {
		return errors.New("serve has no --http flag; PocketBase changed its serve command")
	}
	if err := f.Value.Set(value); err != nil {
		return fmt.Errorf("default --%s: %w", f.Name, err)
	}
	f.DefValue = value
	return nil
}
