// @file recovery_test.go
// @description Tests for the recovery key format (round trip, typo detection), derived secrets and WriteKey.
package secrets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testBox(t *testing.T, fill byte) *Box {
	t.Helper()
	b, err := New(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecoveryKeyRoundTripAndTypos(t *testing.T) {
	b := testBox(t, 7)
	k := b.RecoveryKey()
	if strings.Count(k, "-") != 10 || len(k) != 55+10 {
		t.Fatalf("shape of %q", k)
	}
	got, err := ParseRecoveryKey(strings.ToLower(strings.ReplaceAll(k, "-", " ")))
	if err != nil || !bytes.Equal(got, bytes.Repeat([]byte{7}, 32)) {
		t.Fatalf("round trip: %v %x", err, got)
	}
	typo := []byte(k)
	typo[0] = map[byte]byte{'A': 'B'}[typo[0]]
	if typo[0] == 0 {
		typo[0] = 'A'
	}
	if _, err := ParseRecoveryKey(string(typo)); !errors.Is(err, ErrRecoveryKey) {
		t.Errorf("typo accepted: %v", err)
	}
	if _, err := ParseRecoveryKey("ABCDE"); !errors.Is(err, ErrRecoveryKey) {
		t.Errorf("short key accepted: %v", err)
	}
}

func TestDeriveIsStableAndKeyed(t *testing.T) {
	a, b := testBox(t, 1), testBox(t, 2)
	if a.Derive("x") != a.Derive("x") || a.Derive("x") == a.Derive("y") || a.Derive("x") == b.Derive("x") {
		t.Fatal("derive must be stable per key and label, and differ between keys and labels")
	}
}

func TestWriteKeyReplacesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "secret.key")
	if err := WriteKey(p, bytes.Repeat([]byte{9}, 32)); err != nil {
		t.Fatal(err)
	}
	b, err := LoadOrCreate(p)
	if err != nil || b.Derive("x") != testBox(t, 9).Derive("x") {
		t.Fatalf("load: %v", err)
	}
	if _, err := os.Stat(p + ".new"); err == nil {
		t.Error("temporary file left behind")
	}
	if err := WriteKey(p, []byte("short")); err == nil {
		t.Error("short key accepted")
	}
}
