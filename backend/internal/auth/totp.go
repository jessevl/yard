// @file totp.go
// @description TOTP (RFC 6238, SHA-1, 30 s steps, 6 digits): the second factor every admin signs in with.
// Used by: internal/auth (setup and login).
//
// Written on the standard library rather than adding a dependency: generation is twenty lines, and the RFC's own test
// vectors pin it down. Codes are accepted one step either side for clock drift, and never twice (the caller stores the
// step it accepted).
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30
	totpDigits = 6
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret returns a random 160-bit seed in base32, as authenticator apps expect.
func newTOTPSecret() (string, error) {
	seed := make([]byte, 20)
	if _, err := rand.Read(seed); err != nil {
		return "", fmt.Errorf("generate TOTP seed: %w", err)
	}
	return b32.EncodeToString(seed), nil
}

// totpStep is the time step a moment falls in.
func totpStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// hotp is RFC 4226's HOTP for a counter, with the given number of digits.
func hotp(seed []byte, counter int64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	mac := hmac.New(sha1.New, seed)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

// totpCode is the code for a base32 secret at a time step.
func totpCode(secret string, step int64) (string, error) {
	seed, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("TOTP secret: %w", err)
	}
	return hotp(seed, step, totpDigits), nil
}

// verifyTOTP checks code against the secret at now, one step either side, and refuses steps at or before lastStep
// (so a code can't be replayed). It returns the step that matched.
func verifyTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	current := totpStep(now)
	for _, step := range []int64{current - 1, current, current + 1} {
		if step <= lastStep {
			continue
		}
		want, err := totpCode(secret, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// otpauthURL is what authenticator apps scan: otpauth://totp/Yard:<account>?secret=…&issuer=Yard.
func otpauthURL(account, host, secret string) string {
	label := "Yard:" + account
	if host != "" {
		label += "@" + host
	}
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", "Yard")
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(totpDigits))
	q.Set("period", fmt.Sprint(totpPeriod))
	return "otpauth://totp/" + url.PathEscape(label) + "?" + q.Encode()
}
