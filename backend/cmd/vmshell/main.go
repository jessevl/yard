// @file main.go
// @description Test client for the container shell and the host shell: takes a ticket, opens the WebSocket like the browser does, runs one command in the shell and checks its output. It is a tool for the WSL acceptance runs, not part of Yard.
// Used by: scripts/vm-apps.sh (the container shell) and scripts/vm-host.sh (the host shell), both built for the distro by scripts/vm.sh.
//
// Usage: vmshell <base url> <token> <container|host> [command]
//
// Without a command it runs `echo yard-$((20+22))` and exits 0 when that printed yard-42 (the shell echoes the typed text, which
// holds the expression, so only a working shell prints 42) and the shell then reported exit code 0. With a command it runs it
// between two markers that only the shell can compute and prints exactly what the command printed; the shell's exit code is
// reported on stderr and decides the status. The host shell has a login shell on the other end, so the command is typed after
// it is ready, never passed as an argument to login.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"
)

func main() {
	if len(os.Args) < 4 || len(os.Args) > 5 {
		fmt.Fprintln(os.Stderr, "usage: vmshell <base url> <token> <container|host> [command]")
		os.Exit(2)
	}
	command := ""
	if len(os.Args) == 5 {
		command = os.Args[4]
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3], command); err != nil {
		fmt.Fprintln(os.Stderr, "vmshell:", err)
		os.Exit(1)
	}
}

// marked finds what the command printed between the two lines that only a shell that evaluated $((6*7)) can print.
var marked = regexp.MustCompile(`B42B\n([\s\S]*?)\n?E42E`)

// promptEnd matches output that ends at a shell prompt ($ or #, then a space), after the colour codes and the terminal title and context sequences Ubuntu's bash adds.
var promptEnd = regexp.MustCompile(`[$#] (\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\))*$`)

func run(base, token, target, command string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	// Yard's own certificate is self-signed on :7443; the run checks the shell, not the certificate.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}

	ticketURL := base + "/api/yard/containers/" + target + "/shell"
	if target == "host" {
		ticketURL = base + "/api/yard/host/shell"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ticketURL, nil)
	req.Header.Set("Authorization", token)
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ticket: %w", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ticket answered %d: %s", res.StatusCode, body)
	}
	var t struct{ Ticket, Socket string }
	if err := json.Unmarshal(body, &t); err != nil || t.Ticket == "" {
		return fmt.Errorf("ticket answer %s: %v", body, err)
	}

	wsURL := "wss" + strings.TrimPrefix(base, "https") + t.Socket + "?ticket=" + t.Ticket + "&cols=200&rows=30"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: client,
		HTTPHeader: http.Header{"Origin": {base}},
	})
	if err != nil {
		return fmt.Errorf("socket: %w", err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)

	typed := "echo yard-$((20+22))\n"
	if command != "" {
		typed = "stty -echo; echo B$((6*7))B; " + command + "\necho E$((6*7))E; exit\n"
	}
	var out bytes.Buffer
	sent := false
	// A login shell on a real host prints its message of the day first, and login(1) drops what was typed before it ends
	// its start, so the host shell gets the line only once a prompt has been printed.
	waiting := false
	typeNow := func() error {
		waiting = false
		sent = true
		return conn.Write(ctx, websocket.MessageBinary, []byte(typed))
	}
	exit := -2
	for exit == -2 {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("read (output so far %q): %w", out.String(), err)
		}
		if kind == websocket.MessageBinary {
			out.Write(data)
			if waiting && promptEnd.Match(out.Bytes()) {
				if err := typeNow(); err != nil {
					return err
				}
				continue
			}
			if sent && command == "" && strings.Contains(out.String(), "yard-42") {
				sent = false
				if err := conn.Write(ctx, websocket.MessageBinary, []byte("exit\n")); err != nil {
					return err
				}
			}
			continue
		}
		var m struct {
			Type string
			Code int
		}
		_ = json.Unmarshal(data, &m)
		switch m.Type {
		case "ready":
			if target == "host" {
				waiting = true
				continue
			}
			if err := typeNow(); err != nil {
				return err
			}
		case "exit":
			exit = m.Code
		case "error":
			return fmt.Errorf("shell error: %s", data)
		}
	}
	if command == "" {
		if !strings.Contains(out.String(), "yard-42") {
			return fmt.Errorf("no yard-42 in output %q", out.String())
		}
		if exit != 0 {
			return fmt.Errorf("shell exited with %d", exit)
		}
		fmt.Println("yard-42, exit 0")
		return nil
	}
	m := marked.FindStringSubmatch(strings.ReplaceAll(out.String(), "\r", ""))
	if m == nil {
		return fmt.Errorf("no marked output in %q (exit %d)", out.String(), exit)
	}
	fmt.Println(m[1])
	fmt.Fprintf(os.Stderr, "exit %d\n", exit)
	if exit != 0 {
		return fmt.Errorf("shell exited with %d", exit)
	}
	return nil
}
