// @file totp_test.go
// @description Tests TOTP against RFC 6238's SHA-1 vectors, clock drift, replay refusal and the otpauth URL.
package auth

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B uses the ASCII seed "12345678901234567890" and 8-digit codes.
func TestHOTPRFC6238Vectors(t *testing.T) {
	seed := []byte("12345678901234567890")
	cases := map[int64]string{
		59:          "94287082",
		1111111109:  "07081804",
		1111111111:  "14050471",
		1234567890:  "89005924",
		2000000000:  "69279037",
		20000000000: "65353130",
	}
	for unix, want := range cases {
		if got := hotp(seed, totpStep(time.Unix(unix, 0)), 8); got != want {
			t.Errorf("T=%d: got %s, want %s", unix, got, want)
		}
	}
}

func TestVerifyTOTP(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	now := time.Unix(1111111111, 0)
	step := totpStep(now)
	code, err := totpCode(secret, step)
	if err != nil {
		t.Fatal(err)
	}
	if code != "050471" {
		t.Fatalf("6-digit code %s, want the vector's last six digits 050471", code)
	}

	if got, ok := verifyTOTP(secret, code, now, 0); !ok || got != step {
		t.Fatalf("current code refused: %d %v", got, ok)
	}
	if _, ok := verifyTOTP(secret, "050 471", now, 0); !ok {
		t.Fatal("a code typed with a space must be accepted")
	}
	// One step of drift either way is fine; two is not.
	if _, ok := verifyTOTP(secret, code, now.Add(30*time.Second), 0); !ok {
		t.Fatal("one step late refused")
	}
	if _, ok := verifyTOTP(secret, code, now.Add(61*time.Second), 0); ok {
		t.Fatal("two steps late accepted")
	}
	// Replay: once step was used, the same code is refused.
	if _, ok := verifyTOTP(secret, code, now, step); ok {
		t.Fatal("replayed code accepted")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := verifyTOTP(secret, bad, now, 0); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestNewSecretAndURL(t *testing.T) {
	s, err := newTOTPSecret()
	if err != nil || len(s) != 32 {
		t.Fatalf("secret %q (%d chars) %v", s, len(s), err)
	}
	u := otpauthURL("jelle", "orchard", s)
	if !strings.HasPrefix(u, "otpauth://totp/Yard:jelle@orchard?") || !strings.Contains(u, "secret="+s) || !strings.Contains(u, "issuer=Yard") {
		t.Fatalf("url %s", u)
	}
}
