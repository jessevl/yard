// @file secrets_test.go
// @description Tests sealing round trips, tamper detection, wrong keys, and that the key file is created once and reused.
package secrets

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSealOpen(t *testing.T) {
	box, err := LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, "JBSWY3DP") {
		t.Fatalf("not sealed: %q", sealed)
	}
	again, _ := box.Seal("JBSWY3DPEHPK3PXP")
	if again == sealed {
		t.Fatal("two seals of the same value must differ (random nonce)")
	}
	plain, err := box.Open(sealed)
	if err != nil || plain != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("open: %q %v", plain, err)
	}
}

func TestTamperAndWrongKey(t *testing.T) {
	dir := t.TempDir()
	box, _ := LoadOrCreate(filepath.Join(dir, "a.key"))
	other, _ := LoadOrCreate(filepath.Join(dir, "b.key"))
	sealed, _ := box.Seal("secret")

	// Flip one bit of the ciphertext itself (not a base64 character, whose low bits may be padding).
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0x01
	tampered := "v1:" + base64.StdEncoding.EncodeToString(raw)
	for name, in := range map[string]string{"tampered": tampered, "plain": "secret", "empty": "", "short": "v1:AAAA"} {
		if _, err := box.Open(in); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: err %v, want ErrOpen", name, err)
		}
	}
	if _, err := other.Open(sealed); !errors.Is(err, ErrOpen) {
		t.Fatalf("wrong key: err %v", err)
	}
}

func TestKeyIsCreatedOnceAndReused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "secret.key")
	first, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := first.Seal("keep me")
	second, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := second.Open(sealed); err != nil || plain != "keep me" {
		t.Fatalf("reloaded key cannot open: %q %v", plain, err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("key mode %v, want 600", info.Mode().Perm())
		}
	}
}

func TestBadKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	if err := os.WriteFile(path, []byte("too short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(path); err == nil {
		t.Fatal("a damaged key file must be an error, never silently replaced")
	}
}
