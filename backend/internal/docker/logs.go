// @file logs.go
// @description Container log streams: the options Yard asks with, the multiplexed stream format and its split into lines.
// Used by: internal/docker (Client.Logs), internal/fakehost, the Logs tab.
//
// A container without a TTY sends its logs multiplexed: each frame has an 8-byte header (stream byte, three zero
// bytes, big-endian payload length) so stdout and stderr can share one connection. A container with a TTY sends one
// raw stream with no headers. Lines are reassembled per stream, since a frame can end in the middle of a line.
package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// LogOptions narrow GET /containers/{id}/logs. Both stdout and stderr are always requested.
type LogOptions struct {
	Tail       int       // lines from the end; 0 means the whole log
	Since      time.Time // zero means from the start
	Timestamps bool      // ask the engine to prefix each line with its time; LogLine.Time carries it
	Follow     bool      // keep streaming new lines until ctx is cancelled
}

// Stream says which output a log line came from.
type Stream string

const (
	Stdout Stream = "stdout"
	Stderr Stream = "stderr"
)

// LogLine is one line of a container's output, without its trailing newline.
type LogLine struct {
	Stream Stream    `json:"stream"`
	Time   time.Time `json:"time,omitzero"` // set when LogOptions.Timestamps was on
	Text   string    `json:"text"`
}

// maxFrame bounds one multiplexed frame. The engine splits output into frames of at most 32 KiB in practice, so a
// larger length means the stream is not what we think it is; refusing it avoids allocating gigabytes on a bad read.
const maxFrame = 16 << 20

// maxLine bounds one reassembled line; longer output (a minified JSON blob) is split into several LogLines.
const maxLine = 64 << 10

// ErrBadFrame is returned when a multiplexed stream has a header Yard does not understand.
var ErrBadFrame = errors.New("bad log frame header")

// Demux reads a multiplexed log stream and calls fn with each frame's payload. The payload slice is only valid
// during the call.
func Demux(r io.Reader, fn func(Stream, []byte) error) error {
	var hdr [8]byte
	buf := make([]byte, 32<<10)
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read log frame header: %w", err)
		}
		var s Stream
		switch hdr[0] {
		case 0, 1: // 0 is stdin, which the engine only echoes for attached TTY-less sessions; treat it as output
			s = Stdout
		case 2:
			s = Stderr
		default:
			return fmt.Errorf("%w: stream byte %d", ErrBadFrame, hdr[0])
		}
		n := binary.BigEndian.Uint32(hdr[4:])
		if n > maxFrame {
			return fmt.Errorf("%w: frame of %d bytes", ErrBadFrame, n)
		}
		if int(n) > cap(buf) {
			buf = make([]byte, n)
		}
		payload := buf[:n]
		if _, err := io.ReadFull(r, payload); err != nil {
			return fmt.Errorf("read log frame: %w", err)
		}
		if err := fn(s, payload); err != nil {
			return err
		}
	}
}

// lineSplitter reassembles lines per stream from chunks that may end mid-line.
type lineSplitter struct {
	timestamps bool
	fn         func(LogLine) error
	pending    map[Stream][]byte
}

func newLineSplitter(timestamps bool, fn func(LogLine) error) *lineSplitter {
	return &lineSplitter{timestamps: timestamps, fn: fn, pending: map[Stream][]byte{}}
}

func (l *lineSplitter) write(s Stream, p []byte) error {
	buf := append(l.pending[s], p...)
	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			break
		}
		if err := l.emit(s, buf[:i]); err != nil {
			return err
		}
		buf = buf[i+1:]
	}
	for len(buf) >= maxLine {
		if err := l.emit(s, buf[:maxLine]); err != nil {
			return err
		}
		buf = buf[maxLine:]
	}
	// Copy the remainder so the next chunk never writes into the caller's buffer.
	l.pending[s] = append([]byte(nil), buf...)
	return nil
}

// flush emits what is left once the stream ends: a last line without a newline.
func (l *lineSplitter) flush() error {
	for _, s := range []Stream{Stdout, Stderr} {
		if len(l.pending[s]) > 0 {
			if err := l.emit(s, l.pending[s]); err != nil {
				return err
			}
			l.pending[s] = nil
		}
	}
	return nil
}

func (l *lineSplitter) emit(s Stream, raw []byte) error {
	text := strings.TrimSuffix(string(raw), "\r")
	line := LogLine{Stream: s, Text: text}
	if l.timestamps {
		// The engine writes RFC 3339 with nanoseconds and one space before the line.
		if ts, rest, ok := strings.Cut(text, " "); ok {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				line.Time, line.Text = t, rest
			}
		}
	}
	return l.fn(line)
}

// ReadLogs reads a log stream and calls fn per line. multiplexed says whether the stream carries frame headers
// (no TTY) or is raw (TTY, everything on stdout).
func ReadLogs(r io.Reader, multiplexed, timestamps bool, fn func(LogLine) error) error {
	ls := newLineSplitter(timestamps, fn)
	if multiplexed {
		if err := Demux(r, ls.write); err != nil {
			return err
		}
		return ls.flush()
	}
	br := bufio.NewReaderSize(r, 32<<10)
	buf := make([]byte, 32<<10)
	for {
		n, err := br.Read(buf)
		if n > 0 {
			if werr := ls.write(Stdout, buf[:n]); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			return ls.flush()
		}
		if err != nil {
			return fmt.Errorf("read log stream: %w", err)
		}
	}
}
