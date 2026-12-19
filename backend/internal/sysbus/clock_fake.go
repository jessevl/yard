// @file clock_fake.go
// @description The fake Bus's network time and language, remembering changes like the other fake state.
// Used by: tests and `YARD_HOST=fake`.
package sysbus

import (
	"context"
	"fmt"
	"slices"
)

// FakeLocales are the locales the orchard box has generated.
func FakeLocales() []string { return []string{"C.UTF-8", "en_GB.UTF-8", "en_US.UTF-8", "nl_NL.UTF-8"} }

// NTP implements Bus.
func (f *Fake) NTP(context.Context) (NTPStatus, error) {
	f.record("NTP", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return NTPStatus{Available: true, Enabled: f.ntp, Synchronized: f.ntp}, nil
}

// SetNTP implements Bus.
func (f *Fake) SetNTP(_ context.Context, actor string, on bool) error {
	return f.change(actor, ActionSetNTP, onOff(on), "", false, func() error {
		f.record("SetNTP", actor, onOff(on))
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ntp = on
		return nil
	})
}

// Locale implements Bus.
func (f *Fake) Locale(context.Context) (string, error) {
	f.record("Locale", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locale, nil
}

// SetLocale implements Bus. Like localed, it refuses a locale the box has not generated.
func (f *Fake) SetLocale(_ context.Context, actor, lang string) error {
	if err := ValidLocale(lang); err != nil {
		return err
	}
	return f.change(actor, ActionSetLocale, lang, "", false, func() error {
		f.record("SetLocale", actor, lang)
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Contains(FakeLocales(), lang) {
			return fmt.Errorf("locale %s is not installed", lang)
		}
		f.locale = lang
		return nil
	})
}
