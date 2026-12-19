// @file settings.go
// @description System settings: host name, display name, time zone, network time and language in one view, changed through sysbus. The first-run wizard's identity code is reused, so there is one place that sets a host name and keeps Yard's .local name and proxy config in step.
// Used by: hostsys.go routes.
package hostsys

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/firstrun"
	"yard/internal/sysbus"
)

// SystemView is GET /api/yard/host/system.
type SystemView struct {
	firstrun.IdentityView
	NTP sysbus.NTPStatus `json:"ntp"`
	// Locale is the system language (LANG); Locales are the ones the host has generated.
	Locale  string   `json:"locale"`
	Locales []string `json:"locales"`
	// Warning is set when a change was made but something that follows it was not (the .local name, the proxy).
	Warning string `json:"warning,omitempty"`
}

// SystemChange is PUT /api/yard/host/system; absent fields stay as they are.
type SystemChange struct {
	Hostname   string `json:"hostname"`
	PrettyName string `json:"prettyName"`
	Timezone   string `json:"timezone"`
	NTP        *bool  `json:"ntp"`
	Locale     string `json:"locale"`
}

func (s *Service) system(ctx context.Context) (SystemView, error) {
	var v SystemView
	var err error
	if v.IdentityView, err = s.opts.Identity.Get(ctx); err != nil {
		return v, err
	}
	if v.NTP, err = s.opts.Bus.NTP(ctx); err != nil {
		return v, fmt.Errorf("network time: %w", err)
	}
	if v.Locale, err = s.opts.Bus.Locale(ctx); err != nil {
		return v, fmt.Errorf("language: %w", err)
	}
	v.Locales = InstalledLocales(s.opts.Root, v.Locale)
	return v, nil
}

func (s *Service) getSystem(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	v, err := s.system(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, v)
}

func (s *Service) putSystem(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in SystemChange
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send {\"hostname\", \"prettyName\", \"timezone\", \"ntp\", \"locale\"}; leave out what stays.", nil)
	}
	ctx := e.Request.Context()
	actor := audit.UserActor(e.Auth)
	cur, err := s.system(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	// Validate what only Yard can check before anything changes, so a bad language does not follow a renamed host.
	if in.Locale != "" && in.Locale != cur.Locale && !slices.Contains(cur.Locales, in.Locale) {
		return e.BadRequestError(fmt.Sprintf("This server does not have the language %q installed.", in.Locale), nil)
	}
	if in.NTP != nil && *in.NTP && !cur.NTP.Available {
		return e.Error(http.StatusConflict, "No time service is installed on this server, so network time cannot be switched on.", nil)
	}

	var warning error
	if in.Hostname != "" || in.PrettyName != "" || in.Timezone != "" {
		_, w, err := s.opts.Identity.Set(ctx, actor, firstrun.Identity{Hostname: in.Hostname, PrettyName: in.PrettyName, Timezone: in.Timezone})
		if errors.Is(err, firstrun.ErrInvalidIdentity) {
			return e.BadRequestError(err.Error(), nil)
		}
		if err != nil {
			return e.InternalServerError("", err)
		}
		warning = w
	}
	if in.NTP != nil && *in.NTP != cur.NTP.Enabled {
		if err := s.opts.Bus.SetNTP(ctx, actor, *in.NTP); err != nil {
			return e.InternalServerError("", err)
		}
		s.waitNTP(ctx, *in.NTP)
	}
	if in.Locale != "" && in.Locale != cur.Locale {
		if err := s.opts.Bus.SetLocale(ctx, actor, in.Locale); err != nil {
			if errors.Is(err, sysbus.ErrInvalidName) {
				return e.BadRequestError(err.Error(), nil)
			}
			return e.InternalServerError("", err)
		}
	}
	v, err := s.system(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if warning != nil {
		v.Warning = warning.Error()
	}
	return e.JSON(http.StatusOK, v)
}

// waitNTP gives timedated a moment to report the new state: on a real box SetNTP(false) returns before the NTP property
// follows, so the view that answers the request still said "on". It gives up after 3 seconds.
func (s *Service) waitNTP(ctx context.Context, want bool) {
	for range 15 {
		if st, err := s.opts.Bus.NTP(ctx); err != nil || st.Enabled == want {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// InstalledLocales lists the locales the host has: the ones /etc/locale.gen generates plus directories under
// /usr/lib/locale (C.utf8 and friends), always including current. Names are normalised to the "xx_YY.UTF-8" spelling
// localed uses. root is the host's root; nil gives just current.
func InstalledLocales(root fs.FS, current string) []string {
	set := map[string]bool{}
	if current != "" {
		set[normalizeLocale(current)] = true
	}
	if root != nil {
		if data, err := fs.ReadFile(root, "etc/locale.gen"); err == nil {
			for _, name := range ParseLocaleGen(data) {
				set[name] = true
			}
		}
		if entries, err := fs.ReadDir(root, "usr/lib/locale"); err == nil {
			for _, en := range entries {
				if en.IsDir() && sysbus.ValidLocale(en.Name()) == nil {
					set[normalizeLocale(en.Name())] = true
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// ParseLocaleGen returns the locales /etc/locale.gen generates: its uncommented lines, "en_US.UTF-8 UTF-8" giving en_US.UTF-8.
func ParseLocaleGen(data []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if f := strings.Fields(line); len(f) >= 1 && sysbus.ValidLocale(f[0]) == nil {
			out = append(out, normalizeLocale(f[0]))
		}
	}
	return out
}

// normalizeLocale spells the codeset the way localed reports it: "en_US.utf8" is "en_US.UTF-8".
func normalizeLocale(name string) string {
	base, codeset, ok := strings.Cut(name, ".")
	if !ok {
		return name
	}
	if strings.EqualFold(strings.ReplaceAll(codeset, "-", ""), "utf8") {
		return base + ".UTF-8"
	}
	return name
}
