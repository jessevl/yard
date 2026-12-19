// @file clock.go
// @description NTP and locale over the host's bus: timedated's SetNTP and NTP status, and localed's Locale and SetLocale.
// Used by: internal/hostsys (system settings).
//
// Only the language (LANG) is exposed. Per-category LC_* overrides are a power-user detail; SetLocale replaces the
// whole set with LANG, which also clears overrides someone set by hand, and the API says so.
package sysbus

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	localeDest = "org.freedesktop.locale1"
	localePath = dbus.ObjectPath("/org/freedesktop/locale1")
)

// Audit actions for the clock and language.
const (
	ActionSetNTP    = "host.ntp"
	ActionSetLocale = "host.locale"
)

// NTPStatus is timedated's view of network time.
type NTPStatus struct {
	// Available is false when no NTP service (systemd-timesyncd, chrony) is installed.
	Available bool `json:"available"`
	// Enabled is whether time synchronisation is switched on.
	Enabled bool `json:"enabled"`
	// Synchronized is whether the clock has actually been set from a time server.
	Synchronized bool `json:"synchronized"`
}

// localePattern is a glibc locale name: "en_US.UTF-8", "nl_NL.utf8", "C.UTF-8", "POSIX", "sr_RS@latin".
var localePattern = regexp.MustCompile(`^([A-Za-z]{2,3}(_[A-Za-z]{2,3})?(\.[A-Za-z0-9-]{1,20})?(@[A-Za-z0-9]{1,20})?|C(\.[A-Za-z0-9-]{1,20})?|POSIX)$`)

// ValidLocale reports whether name looks like a locale name. Whether the host has it is localed's answer.
func ValidLocale(name string) error {
	if !localePattern.MatchString(name) {
		return fmt.Errorf("locale %q: %w", name, ErrInvalidName)
	}
	return nil
}

func (s *System) boolProp(ctx context.Context, dest string, path dbus.ObjectPath, iface, name string) (bool, error) {
	v, err := s.prop(ctx, dest, path, iface, name)
	if err != nil {
		return false, err
	}
	b, ok := v.Value().(bool)
	if !ok {
		return false, fmt.Errorf("read %s.%s: got %s, want a boolean", iface, name, v.Signature())
	}
	return b, nil
}

// NTP reads whether network time is available, on, and in sync.
func (s *System) NTP(ctx context.Context) (NTPStatus, error) {
	var st NTPStatus
	var err error
	if st.Available, err = s.boolProp(ctx, timedateDest, timedatePath, timedateDest, "CanNTP"); err != nil {
		return st, err
	}
	if st.Enabled, err = s.boolProp(ctx, timedateDest, timedatePath, timedateDest, "NTP"); err != nil {
		return st, err
	}
	if st.Synchronized, err = s.boolProp(ctx, timedateDest, timedatePath, timedateDest, "NTPSynchronized"); err != nil {
		return st, err
	}
	return st, nil
}

// SetNTP switches network time on or off.
func (s *System) SetNTP(ctx context.Context, actor string, on bool) error {
	return s.change(actor, ActionSetNTP, onOff(on), "", false, func() error {
		return s.c.Call(ctx, timedateDest, timedatePath, timedateDest+".SetNTP", []any{on, false})
	})
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// Locale reads the system language (LANG), "" when none is set.
func (s *System) Locale(ctx context.Context) (string, error) {
	v, err := s.prop(ctx, localeDest, localePath, localeDest, "Locale")
	if err != nil {
		return "", err
	}
	vars, ok := v.Value().([]string)
	if !ok {
		return "", fmt.Errorf("read Locale: got %s, want as", v.Signature())
	}
	for _, kv := range vars {
		if lang, found := strings.CutPrefix(kv, "LANG="); found {
			return lang, nil
		}
	}
	return "", nil
}

// SetLocale sets the system language. localed refuses a locale that is not installed.
func (s *System) SetLocale(ctx context.Context, actor, lang string) error {
	if err := ValidLocale(lang); err != nil {
		return err
	}
	return s.change(actor, ActionSetLocale, lang, "", false, func() error {
		return s.c.Call(ctx, localeDest, localePath, localeDest+".SetLocale", []any{[]string{"LANG=" + lang}, false})
	})
}
