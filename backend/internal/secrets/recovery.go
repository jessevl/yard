// @file recovery.go
// @description The recovery key: the secret key in a form a person can write down and type back, a checksum so a typo is caught, derived secrets (the restic repository password) and writing a recovered key to disk.
// Used by: internal/backups (repository passwords, the recovery key endpoints, restore on a new box).
//
// Cloud backups are unreadable without this key by design: restic repositories are encrypted with a password derived
// from it (Derive), and everything sealed in Yard's database needs it too. A new box opens the settings backup with
// the recovery key and the destination's connection details alone.
package secrets

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// ErrRecoveryKey means a typed recovery key is wrong: not the right length, or a checksum mismatch (a typo).
var ErrRecoveryKey = errors.New("that is not a valid recovery key")

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

const checkLen = 2

func checksum(key []byte) []byte {
	sum := sha256.Sum256(append([]byte("yard-recovery-key-v1"), key...))
	return sum[:checkLen]
}

// RecoveryKey is the key as written down: the key and a 2-byte checksum in base32, in groups of five characters.
func (b *Box) RecoveryKey() string {
	raw := append(append([]byte(nil), b.key...), checksum(b.key)...)
	s := b32.EncodeToString(raw)
	var groups []string
	for len(s) > 5 {
		groups, s = append(groups, s[:5]), s[5:]
	}
	return strings.Join(append(groups, s), "-")
}

// ParseRecoveryKey reads what RecoveryKey made, ignoring case, spaces and dashes, and returns the 32-byte key.
func ParseRecoveryKey(s string) ([]byte, error) {
	clean := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\n", "", "\t", "").Replace(s))
	raw, err := b32.DecodeString(clean)
	if err != nil || len(raw) != chacha20poly1305.KeySize+checkLen {
		return nil, ErrRecoveryKey
	}
	key, check := raw[:chacha20poly1305.KeySize], raw[chacha20poly1305.KeySize:]
	if !hmac.Equal(check, checksum(key)) {
		return nil, ErrRecoveryKey
	}
	return key, nil
}

// Derive returns a stable secret for label that only this key can produce: base64url(HMAC-SHA256(key, label)). Yard
// uses it for restic repository passwords, so a repository can be opened on a new box from the recovery key alone.
func (b *Box) Derive(label string) string {
	m := hmac.New(sha256.New, b.key)
	m.Write([]byte("yard-derive-v1:" + label))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// WriteKey replaces the key file at path with key (mode 600), through a temporary file so a crash never leaves half a key.
func WriteKey(path string, key []byte) error {
	if len(key) != chacha20poly1305.KeySize {
		return fmt.Errorf("secret key must be %d bytes, got %d", chacha20poly1305.KeySize, len(key))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create key directory: %w", err)
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		return fmt.Errorf("write secret key: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace secret key: %w", err)
	}
	return nil
}
