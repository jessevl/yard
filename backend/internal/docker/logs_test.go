// @file logs_test.go
// @description Tests the multiplexed log format: frames split mid-line, interleaved streams, bad headers and long lines.
package docker

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestReadLogsInterleavedStreams(t *testing.T) {
	// stdout's line is split across frames with a stderr line in between; each stream keeps its own partial line.
	in := bytes.Join([][]byte{frame(1, "hel"), frame(2, "oops\n"), frame(1, "lo\nworld")}, nil)
	var got []string
	if err := ReadLogs(bytes.NewReader(in), true, false, func(l LogLine) error {
		got = append(got, string(l.Stream)+":"+l.Text)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "stderr:oops|stdout:hello|stdout:world" {
		t.Fatalf("got %q", got)
	}
}

func TestReadLogsBadFrame(t *testing.T) {
	err := ReadLogs(bytes.NewReader([]byte("plain text, not frames")), true, false, func(LogLine) error { return nil })
	if !errors.Is(err, ErrBadFrame) {
		t.Fatalf("err = %v, want ErrBadFrame", err)
	}
	trunc := frame(1, "hello")[:10]
	if err := ReadLogs(bytes.NewReader(trunc), true, false, func(LogLine) error { return nil }); err == nil {
		t.Fatal("truncated frame read without error")
	}
}

func TestReadLogsSplitsHugeLines(t *testing.T) {
	long := strings.Repeat("x", maxLine+10)
	var lens []int
	if err := ReadLogs(strings.NewReader(long+"\n"), false, false, func(l LogLine) error {
		lens = append(lens, len(l.Text))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(lens) != 2 || lens[0] != maxLine || lens[1] != 10 {
		t.Fatalf("line lengths = %v", lens)
	}
}

func TestReadLogsBadTimestampKeepsText(t *testing.T) {
	var got LogLine
	_ = ReadLogs(strings.NewReader("not-a-time rest\n"), false, true, func(l LogLine) error { got = l; return nil })
	if !got.Time.IsZero() || got.Text != "not-a-time rest" {
		t.Fatalf("got %+v", got)
	}
}
