// @file lines_test.go
// @description Tests for Cmd.OnStdoutLine (line splitting, the unterminated last line) and for Fake.Chain.
package hostexec

import (
	"context"
	"reflect"
	"testing"
)

func TestLineWriterSplitsAcrossWrites(t *testing.T) {
	var got []string
	w := &lineWriter{fn: func(b []byte) { got = append(got, string(b)) }}
	_, _ = w.Write([]byte("one\ntw"))
	_, _ = w.Write([]byte("o\r\n\nthree"))
	w.flush()
	if want := []string{"one", "two", "three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}

func TestFakeCallsOnStdoutLineAndChainsHandlers(t *testing.T) {
	f := NewFake(Options{Allow: LocalDefault()})
	f.Handle(func(c Cmd) (Answer, bool) { return Answer{}, false })
	f.Chain(func(c Cmd) (Answer, bool) { return Answer{Stdout: "a\nb\n"}, c.Name == "restic" })
	var got []string
	_, err := f.Run(context.Background(), Cmd{Name: "restic", Args: []string{"version"}, OnStdoutLine: func(b []byte) { got = append(got, string(b)) }})
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("err %v lines %q", err, got)
	}
}
