// @file managed.go
// @description The two variables that make a suite app managed by Yard (docs/api/suite-accounts.md): <PREFIX>_YARD_URL (Yard's address, the one put first in SUITE_APPS) and <PREFIX>_SUITE_SECRET (32 random bytes, hex, sealed in the apps record and written to .env like the setup token). Both are added to an app's compose file as ${NAME} lines at install and, for an app installed before, by the same job that keeps SUITE_APPS current. The secret is made once and never replaced; YARD_URL follows Yard's address. While Yard cannot tell its address nothing is added or removed, so a failed read never turns a managed app standalone.
// Used by: install.go, suiteapps.go, push.go, oidc.go.
package suite

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"yard/internal/deploy"
)

func (a App) yardURLVar() string     { return a.Prefix + "_YARD_URL" }
func (a App) suiteSecretVar() string { return a.Prefix + "_SUITE_SECRET" }

// newSuiteSecret is 32 random bytes, hex encoded (64 characters), as the contract says.
func newSuiteSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate suite secret: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// managedCompose adds the two lines when Yard has an address; otherwise it leaves the file alone.
func (s *Service) managedCompose(a App, text, yard string) string {
	if yard == "" {
		return text
	}
	return WithEnvLines(text, a.yardURLVar(), a.suiteSecretVar())
}

// managedEntries are the variables to set now: YARD_URL always (it follows Yard's address) and the secret only when
// the app has none yet.
func (s *Service) managedEntries(a App, yard string) ([]deploy.EnvEntry, error) {
	if yard == "" {
		return nil, nil
	}
	out := []deploy.EnvEntry{{Name: a.yardURLVar(), Value: yard}}
	if _, ok, err := s.deploy.EnvValue(a.ID, a.suiteSecretVar()); err != nil {
		return nil, err
	} else if !ok {
		sec, err := newSuiteSecret()
		if err != nil {
			return nil, err
		}
		out = append(out, deploy.EnvEntry{Name: a.suiteSecretVar(), Value: sec, Secret: true})
	}
	return out, nil
}

// managedInstall is managedCompose and managedEntries for an app that does not exist yet.
func (s *Service) managedInstall(a App, text string) (string, []deploy.EnvEntry, error) {
	yard := s.yardAddress()
	if yard == "" {
		return text, nil, nil
	}
	sec, err := newSuiteSecret()
	if err != nil {
		return "", nil, err
	}
	return s.managedCompose(a, text, yard), []deploy.EnvEntry{
		{Name: a.yardURLVar(), Value: yard},
		{Name: a.suiteSecretVar(), Value: sec, Secret: true},
	}, nil
}

// managedCurrent reports whether the files already carry what managedEntries would set.
func (s *Service) managedCurrent(a App, has func(string) bool) (bool, error) {
	yard := s.yardAddress()
	if yard == "" {
		return true, nil
	}
	got, ok, err := s.deploy.EnvValue(a.ID, a.yardURLVar())
	if err != nil {
		return false, err
	}
	if !ok || strings.TrimRight(got, "/") != yard || !has(a.yardURLVar()) || !has(a.suiteSecretVar()) {
		return false, nil
	}
	_, ok, err = s.deploy.EnvValue(a.ID, a.suiteSecretVar())
	return ok, err
}
