// @file people.go
// @description The small surface internal/accounts needs from sign-in: name rules, TOTP enrolment and checking, ending a person's sessions, and the hook that creates the Linux and Samba account of the first admin.
// Used by: internal/accounts, internal/server (wiring).
//
// internal/accounts imports this package for RequireAdmin, so anything this package needs from accounts is an
// interface defined here.
package auth

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLength is the shortest password Yard accepts for a person.
const MinPasswordLength = minPasswordLength

// CheckName returns why a Linux name can't be used for a person, or "".
func CheckName(name string) string { return checkName(name) }

// NewTOTPSecret returns a fresh base32 TOTP seed.
func NewTOTPSecret() (string, error) { return newTOTPSecret() }

// OTPAuthURL is the otpauth:// URL an authenticator app scans for secret.
func OTPAuthURL(account, host, secret string) string { return otpauthURL(account, host, secret) }

// AccountSync is what sign-in asks of internal/accounts. It is optional: tests of sign-in alone leave it unset.
type AccountSync interface {
	// CreateFirstAdmin makes the Linux and Samba accounts for the admin created in setup and returns
	// the fields to store on the Yard record (uid, baselines…). An existing Linux user of that name is adopted.
	CreateFirstAdmin(ctx context.Context, name, password string) (map[string]any, error)
	// AfterLogin completes work that had to wait for the plaintext password, such as the Samba user when Samba was
	// not installed at setup. It is best effort and never fails a sign-in.
	AfterLogin(ctx context.Context, user *core.Record, password string)
}

// SetAccountSync connects sign-in to the Linux and Samba accounts. Call it before Routes.
func (s *Service) SetAccountSync(a AccountSync) { s.accounts = a }

// CheckCode verifies a TOTP code for a person and records the step, so the code can't be used again. It is the same
// check sign-in makes, for the places that re-ask for the second factor (changing one's own password).
func (s *Service) CheckCode(user *core.Record, code string) bool {
	secret, err := s.box.Open(user.GetString("totpSecret"))
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh, err := s.app.FindRecordById("users", user.Id)
	if err != nil {
		return false
	}
	step, ok := verifyTOTP(secret, code, s.now(), int64(fresh.GetInt("totpLastStep")))
	if !ok {
		return false
	}
	fresh.Set("totpLastStep", step)
	return s.app.Save(fresh) == nil
}

// SealSecret seals a TOTP seed for storing on a record.
func (s *Service) SealSecret(secret string) (string, error) { return s.box.Seal(secret) }

// RevokeUserSessions signs a person out everywhere (removal, password reset, new authenticator). It returns how many
// sessions it ended.
func (s *Service) RevokeUserSessions(userID string) (int, error) {
	live, err := s.activeSessions(userID)
	if err != nil {
		return 0, err
	}
	for _, r := range live {
		if err := s.revoke(r); err != nil {
			return 0, err
		}
	}
	return len(live), nil
}

// DeleteUserSessions removes every session record of a person, for removing the person.
func (s *Service) DeleteUserSessions(userID string) error {
	var all []*core.Record
	if err := s.app.RecordQuery("sessions").AndWhere(dbx.HashExp{"user": userID}).All(&all); err != nil {
		return fmt.Errorf("find sessions: %w", err)
	}
	for _, r := range all {
		if err := s.app.Delete(r); err != nil {
			return fmt.Errorf("delete session %s: %w", r.Id, err)
		}
	}
	return nil
}

// SpendPasswordCheck spends the time of one password check, so an unknown name costs the same as a wrong password.
func SpendPasswordCheck(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
}

// TOTPCodeAt is the code an authenticator shows for secret at t. Tests of packages that sign people in use it.
func TOTPCodeAt(secret string, t time.Time) (string, error) { return totpCode(secret, totpStep(t)) }

// CheckEmail returns the e-mail address cleaned up (trimmed, lower case), or why it can't be used. One plain address:
// no display name, no list, at most 254 characters (the suite contract's limit).
func CheckEmail(raw string) (string, string) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", "Enter an e-mail address."
	}
	addr, err := mail.ParseAddress(email)
	_, domain, _ := strings.Cut(email, "@")
	if err != nil || addr.Address != email || len(email) > 254 || strings.ContainsAny(email, " <>,;\"") || !strings.Contains(domain, ".") {
		return "", "That e-mail address doesn't look right."
	}
	return email, ""
}

// SessionToken signs a new token for user bound to an existing session. PocketBase ends every token of an account when its
// password or e-mail changes (the token key is renewed), so a person who changes either themselves is handed a new one
// for the session they are in, and stays signed in.
func SessionToken(user *core.Record, sessionID string) (string, error) {
	return sessionToken(user, sessionID, false)
}

// CheckSealedCode checks a code against a sealed seed that is not yet on the account (an authenticator being set up).
// It returns the time step to store as totpLastStep when the code is right.
func (s *Service) CheckSealedCode(sealed, code string) (int64, bool) {
	secret, err := s.box.Open(sealed)
	if err != nil {
		return 0, false
	}
	return verifyTOTP(secret, code, s.now(), 0)
}
