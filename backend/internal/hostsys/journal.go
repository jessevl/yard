// @file journal.go
// @description The journal viewer: `journalctl -o json` through hostexec, parsed into entries, listed newest first with a unit filter, search, time range and cursor paging, and followed live by bounded polling.
// Used by: hostsys.go routes.
//
// Paging uses journalctl's own cursors: with -r (newest first), `--after-cursor C` continues with the entries older
// than C, so "next" is the cursor of the last entry on the page. The live view never uses `-f` (the allowlist refuses
// it): it asks for entries after the last cursor every couple of seconds and ends after a fixed time, so a closed
// browser can never leave a journalctl process behind.
package hostsys

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/sysbus"
)

const (
	defaultLogLimit = 200
	maxLogLimit     = 1000
)

// LogEntry is one journal entry.
type LogEntry struct {
	Cursor string    `json:"cursor"`
	Time   time.Time `json:"time"`
	// Unit is the systemd unit that logged it (empty for the kernel and other non-unit sources); Identifier is the program name.
	Unit       string `json:"unit"`
	Identifier string `json:"identifier"`
	PID        int    `json:"pid,omitempty"`
	// Priority is syslog's 0 (emergency) to 7 (debug); Level is its word: error, warning, notice, info, debug.
	Priority int    `json:"priority"`
	Level    string `json:"level"`
	Message  string `json:"message"`
	Boot     string `json:"boot,omitempty"`
}

// LogPage is GET /api/yard/host/logs.
type LogPage struct {
	Entries []LogEntry `json:"entries"`
	// Next is the cursor to pass as `cursor` for the following (older) page; empty when this page was the last.
	Next string `json:"next"`
}

var levels = [8]string{"error", "error", "error", "error", "warning", "notice", "info", "debug"}

// ParseJournal parses `journalctl -o json` output: one JSON object per line. A line that is not an entry is skipped,
// because a corrupt record must not hide the rest of the journal.
func ParseJournal(data []byte) []LogEntry {
	entries := []LogEntry{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var raw map[string]json.RawMessage
		if json.Unmarshal(line, &raw) != nil {
			continue
		}
		e := LogEntry{
			Cursor:     field(raw, "__CURSOR"),
			Unit:       field(raw, "_SYSTEMD_UNIT"),
			Identifier: field(raw, "SYSLOG_IDENTIFIER"),
			Message:    field(raw, "MESSAGE"),
			Boot:       field(raw, "_BOOT_ID"),
			Priority:   6,
		}
		if us, err := strconv.ParseInt(field(raw, "__REALTIME_TIMESTAMP"), 10, 64); err == nil {
			e.Time = time.UnixMicro(us).UTC()
		}
		if p, err := strconv.Atoi(field(raw, "PRIORITY")); err == nil && p >= 0 && p <= 7 {
			e.Priority = p
		}
		e.Level = levels[e.Priority]
		e.PID, _ = strconv.Atoi(field(raw, "_PID"))
		if e.Cursor == "" {
			continue
		}
		entries = append(entries, e)
	}
	return entries
}

// field reads a journal field. Most are strings; a field with unprintable bytes is an array of byte values (journalctl
// does that for binary MESSAGEs), a repeated field is an array of strings, and a huge one is null.
func field(raw map[string]json.RawMessage, key string) string {
	v, ok := raw[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var bytesArr []uint8
	if json.Unmarshal(v, &bytesArr) == nil {
		return strings.ToValidUTF8(string(bytesArr), "�")
	}
	var many []string
	if json.Unmarshal(v, &many) == nil && len(many) > 0 {
		return many[0]
	}
	return ""
}

// logQuery is what a request asks of the journal.
type logQuery struct {
	unit, search, cursor string
	since, until         time.Time
	regex, boot, oldest  bool
	// window is how far back a search looks when the request gave no since: "24h" (the default), "7d", "30d" or "all".
	window string
	limit  int
}

// searchWindows maps the range a search covers to journalctl's own relative form. A search (-g) reads every entry it
// scans, so on a big journal an unbounded one takes a minute; the default is the last 24 hours and the person asks
// for more. The empty string is the default.
var searchWindows = map[string]string{"": "24 hours ago", "24h": "24 hours ago", "7d": "7 days ago", "30d": "30 days ago", "all": ""}

// parseTime accepts RFC 3339 or unix seconds.
func parseTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 0 {
		return time.Unix(n, 0).UTC(), true
	}
	return time.Time{}, false
}

var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9=;_.-]{1,512}$`)

// parseLogQuery reads the query string; the message is the 400 to send.
func parseLogQuery(q map[string][]string) (logQuery, string) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	lq := logQuery{unit: get("unit"), search: get("q"), cursor: get("cursor"), limit: defaultLogLimit,
		window: get("range"), regex: get("regex") == "true", boot: get("boot") == "true", oldest: get("order") == "asc"}
	if lq.unit != "" && sysbus.ValidUnit(lq.unit) != nil {
		return lq, "unit must be a systemd unit name such as docker.service."
	}
	if len(lq.search) > 150 {
		return lq, "q can be up to 150 characters."
	}
	if _, ok := searchWindows[lq.window]; !ok {
		return lq, "range must be 24h, 7d, 30d or all."
	}
	if lq.cursor != "" && !cursorPattern.MatchString(lq.cursor) {
		return lq, "cursor is not one this server gave."
	}
	if v := get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLogLimit {
			return lq, fmt.Sprintf("limit must be a number from 1 to %d.", maxLogLimit)
		}
		lq.limit = n
	}
	for _, f := range []struct {
		key string
		dst *time.Time
	}{{"since", &lq.since}, {"until", &lq.until}} {
		if v := get(f.key); v != "" {
			t, ok := parseTime(v)
			if !ok {
				return lq, f.key + " must be an RFC 3339 time or unix seconds."
			}
			*f.dst = t
		}
	}
	return lq, ""
}

// argv builds the journalctl arguments. Newest first unless oldest is set (the live view reads forward).
//
// A limit of zero leaves out -n. The live view needs that: with -g, --after-cursor and -n together journalctl walks the whole
// journal backwards looking for n matches (43 s on a 700 MB journal) and then prints nothing, while --after-cursor and -g alone
// read forward from the cursor and answer at once.
func (lq logQuery) argv() []string {
	args := []string{"-o", "json"}
	if lq.limit > 0 {
		args = append(args, "-n", strconv.Itoa(lq.limit))
	}
	args = append(args, "--no-pager")
	if !lq.oldest {
		args = append(args, "-r")
	}
	if lq.unit != "" {
		args = append(args, "-u", lq.unit)
	}
	if lq.search != "" {
		pattern := lq.search
		if !lq.regex {
			pattern = regexp.QuoteMeta(pattern)
		}
		args = append(args, "-g", pattern)
	}
	if lq.boot {
		args = append(args, "-b")
	}
	const layout = "2006-01-02 15:04:05"
	if !lq.since.IsZero() {
		args = append(args, "--since", lq.since.UTC().Format(layout)+" UTC")
	} else if rel := searchWindows[lq.window]; lq.search != "" && rel != "" {
		args = append(args, "--since", rel)
	}
	if !lq.until.IsZero() {
		l := layout
		if lq.until.Nanosecond() != 0 {
			l += ".000000"
		}
		args = append(args, "--until", lq.until.UTC().Format(l)+" UTC")
	}
	if lq.cursor != "" {
		args = append(args, "--after-cursor", lq.cursor)
	}
	return args
}

// readJournal runs journalctl for lq. journalctl exits 1 when -g matches nothing; that is an empty page.
func (s *Service) readJournal(ctx context.Context, actor string, lq logQuery) ([]LogEntry, error) {
	res, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "journalctl", Args: lq.argv(), Actor: actor})
	if err != nil {
		if ee, ok := err.(*hostexec.ExitError); ok && ee.Code == 1 && len(bytes.TrimSpace(res.Stdout)) == 0 && strings.TrimSpace(ee.Stderr) == "" {
			return []LogEntry{}, nil
		}
		return nil, fmt.Errorf("read the journal: %w", err)
	}
	return ParseJournal(res.Stdout), nil
}

func (s *Service) getLogs(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	lq, bad := parseLogQuery(e.Request.URL.Query())
	if bad != "" {
		return e.BadRequestError(bad, nil)
	}
	paged, skip := lq.forPage()
	entries, err := s.readJournal(e.Request.Context(), "system", paged)
	if err != nil {
		return e.Error(http.StatusBadGateway, "The server did not give its journal.", err)
	}
	full := len(entries) == paged.limit
	entries = afterCursor(entries, skip)
	page := LogPage{Entries: entries}
	if full && len(entries) > 0 {
		page.Next = entries[len(entries)-1].Cursor
	}
	return e.JSON(http.StatusOK, page)
}

// streamLogs follows the journal as server-sent events: one "log" event per entry, "end" when the bounded time is up.
func (s *Service) streamLogs(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	lq, bad := parseLogQuery(e.Request.URL.Query())
	if bad != "" {
		return e.BadRequestError(bad, nil)
	}
	// The stream starts at "now": the cursor of the newest entry, so history is the list endpoint's job.
	lq.since, lq.until, lq.cursor, lq.window = time.Time{}, time.Time{}, "", "all"
	ctx, cancel := context.WithTimeout(e.Request.Context(), s.opts.TailFor)
	defer cancel()

	// The starting point is the newest entry of the whole journal, never the newest match: a search that matches nothing
	// (or a unit that has not logged yet) would scan the entire journal, and with no cursor the stream would then replay
	// its history from the very first entry instead of starting from now.
	newest := logQuery{limit: 1}
	latest, err := s.readJournal(ctx, "system", newest)
	if err != nil {
		return e.Error(http.StatusBadGateway, "The server did not give its journal.", err)
	}
	cursor := ""
	if len(latest) > 0 {
		cursor = latest[0].Cursor
	}

	w := e.Response
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, ": following\n\n"); err != nil || e.Flush() != nil {
		return nil
	}

	tick := time.NewTicker(s.opts.TailEvery)
	defer tick.Stop()
	poll := lq
	// No -n: see argv. A burst longer than a batch is sent in batches, each one read again from the last cursor.
	const batch = 200
	poll.limit, poll.oldest = 0, true
	for {
		poll.cursor = cursor
		entries, err := s.readJournal(ctx, "system", poll)
		if err != nil {
			if ctx.Err() != nil {
				return nil // the client left or the stream ran its time
			}
			fmt.Fprintf(w, "event: error\ndata: %q\n\n", "The journal could not be read.")
			_ = e.Flush()
			return nil
		}
		more := len(entries) > batch
		if more {
			entries = entries[:batch]
		}
		for _, en := range entries {
			data, merr := json.Marshal(en)
			if merr != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: log\ndata: %s\n\n", data); err != nil {
				return nil
			}
			cursor = en.Cursor
		}
		if len(entries) > 0 {
			if e.Flush() != nil {
				return nil
			}
			if more {
				continue // more waiting
			}
		} else if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || e.Flush() != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			if e.Request.Context().Err() == nil {
				fmt.Fprint(w, "event: end\ndata: {}\n\n")
				_ = e.Flush()
			}
			return nil
		case <-tick.C:
		}
	}
}

// cursorTime reads the wall-clock time out of a journal cursor ("...;t=<hex microseconds>;..."), which journalctl wrote itself.
func cursorTime(cursor string) (time.Time, bool) {
	for _, part := range strings.Split(cursor, ";") {
		if hex, ok := strings.CutPrefix(part, "t="); ok {
			us, err := strconv.ParseInt(hex, 16, 64)
			if err != nil || us <= 0 {
				return time.Time{}, false
			}
			return time.UnixMicro(us).UTC(), true
		}
	}
	return time.Time{}, false
}

// forPage turns a continuation (cursor) into a query journalctl accepts. It refuses --since together with --after-cursor
// ("Please specify only one of --since=, --cursor=, and --after-cursor="), so a page after the first would lose the 24 hour
// window (or any explicit since). Instead the cursor's own time becomes --until and the entries up to the cursor are dropped
// from the answer (skip is the cursor to look for); --since stays and keeps the scan bounded. A cursor without a time (not one
// journalctl wrote) falls back to --after-cursor alone, without a lower bound.
func (lq logQuery) forPage() (logQuery, string) {
	if lq.cursor == "" {
		return lq, ""
	}
	t, ok := cursorTime(lq.cursor)
	if !ok {
		lq.since, lq.window = time.Time{}, "all"
		return lq, ""
	}
	skip := lq.cursor
	lq.cursor = ""
	lq.limit++ // the cursor's own entry comes back and is dropped
	if lq.until.IsZero() || t.Before(lq.until) {
		lq.until = t
	}
	return lq, skip
}

// afterCursor drops the entries up to and including the one with this cursor (the answer starts at the page's cursor because
// --until is inclusive and has only the time to go by). When the cursor is not in the answer nothing is dropped.
func afterCursor(entries []LogEntry, cursor string) []LogEntry {
	if cursor == "" {
		return entries
	}
	for i, e := range entries {
		if e.Cursor == cursor {
			return entries[i+1:]
		}
	}
	return entries
}
