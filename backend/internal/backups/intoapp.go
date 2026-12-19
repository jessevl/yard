// @file intoapp.go
// @description "Back into <app>": whether chosen files of a restore point can go straight back into the app they came from, and the generic, bounded way Yard talks to the app's restore routes. An app says it takes files back with the label `yard.backup.restore` (the base path of its plan, blob and apply routes); Yard offers the choice only for a suite app it manages, whose container carries the label, which is running and whose `/api/suite/info` says `"restore": 1` or more. Generic like the index: the label and the contract, no app name in the code.
// Used by: names.go, intoapp_job.go.
package backups

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"yard/internal/docker"
)

// LabelRestore names the base path of an app's restore routes (`<base>/plan`, `<base>/blob`, `<base>/apply`).
const LabelRestore = "yard.backup.restore"

// SuiteApps is what "Back into <app>" needs of the suite: which apps Yard manages, and one keyed call to an app on
// this box (the suite package owns the key and the address; nothing here sees either).
type SuiteApps interface {
	// Managed returns the app's name when slug is a suite app Yard manages.
	Managed(slug string) (string, bool)
	// BundledLabel is the value of a compose label in the file Yard ships for that app ("" when there is none).
	BundledLabel(slug, label string) string
	// Do calls the app: target starts with /api/suite/, body is streamed (size -1 when unknown) and at most limit
	// bytes of the answer are read. The status is the app's own.
	Do(ctx context.Context, slug, method, target string, body io.Reader, size int64, limit int64) (int, []byte, error)
}

// IntoAppAnswer is the `intoApp` part of GET …/names.
type IntoAppAnswer struct {
	Available bool `json:"available"`
	// Reason is one plain sentence when the choice is shown but cannot be used yet ("Start Drift first").
	Reason string `json:"reason,omitempty"`
}

var restoreBaseRe = regexp.MustCompile(`^/api/suite/[a-z0-9][a-z0-9_-]{0,31}(/[a-z0-9][a-z0-9_-]{0,31}){0,2}$`)

// parseRestoreLabel checks the label's value: a short clean path below /api/suite/, nothing else.
func parseRestoreLabel(v string) (string, bool) {
	v = strings.TrimSpace(v)
	return v, v != "" && path.Clean(v) == v && restoreBaseRe.MatchString(v)
}

// nameApp is the slug of the app a restore point was taken from.
func (s *Service) nameApp(ctx context.Context, actor string, ns *nameSet) (string, error) {
	if ns.meta.App != "" {
		return ns.meta.App, nil
	}
	_, r, err := s.destRepo(ctx, ns.dest)
	if err != nil {
		return "", err
	}
	defer r.Close()
	sn, err := s.snapshot(ctx, r, s.actorFor(actor), ns.snap)
	if err != nil {
		return "", err
	}
	return tagValue(sn.Tags, "app:"), nil
}

// intoAppAnswer is what GET …/names says about putting files back: nil when the app does not take them at all (not a
// suite app Yard manages, or no label and nothing a person could do about it), else available or one plain reason.
func (s *Service) intoAppAnswer(ctx context.Context, slug string) *IntoAppAnswer {
	_, a := s.intoApp(ctx, slug)
	return a
}

// intoApp finds the base path of the app's restore routes and whether the choice can be used now.
func (s *Service) intoApp(ctx context.Context, slug string) (string, *IntoAppAnswer) {
	if s.o.Suite == nil || !slugRe.MatchString(slug) {
		return "", nil
	}
	name, ok := s.o.Suite.Managed(slug)
	if !ok {
		return "", nil
	}
	_, _, cs, err := s.appTarget(ctx, slug)
	if err != nil {
		return "", &IntoAppAnswer{Reason: "Yard could not look at " + name + " just now."}
	}
	base, running := "", false
	for _, c := range cs {
		d, err := s.o.Docker.Inspect(ctx, c.ID)
		if err != nil {
			continue
		}
		if b, ok := parseRestoreLabel(s.labelOf(d, slug, LabelRestore)); ok {
			base, running = b, running || c.State == "running"
		}
	}
	if base == "" {
		return "", &IntoAppAnswer{Reason: "Update " + name + " to use this."}
	}
	if !running {
		return "", &IntoAppAnswer{Reason: "Start " + name + " first."}
	}
	status, raw, err := s.o.Suite.Do(ctx, slug, http.MethodGet, "/api/suite/info", nil, 0, 64<<10)
	if err != nil || status != http.StatusOK {
		return "", &IntoAppAnswer{Reason: name + " is not answering just now."}
	}
	var info struct {
		Restore int `json:"restore"`
	}
	if json.Unmarshal(raw, &info) != nil || info.Restore < 1 {
		return "", &IntoAppAnswer{Reason: "Update " + name + " to use this."}
	}
	return base, &IntoAppAnswer{Available: true}
}

// logText makes text from an app or from an index fit a log line: one line, no control or invisible formatting
// characters, at most max characters. Everything an app answers is untrusted.
func logText(s string, max int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

// labelOf reads a backup label of an app's container. A label on the container always wins. A suite app Yard manages
// may not carry it (Yard wrote its compose file once, at install, and an
// update changes only the image tag), so for those the value comes from the bundled file Yard ships for the app; any
// other app gets no fallback.
func (s *Service) labelOf(d docker.ContainerDetails, slug, label string) string {
	if v := d.Config.Labels[label]; v != "" {
		return v
	}
	if s.o.Suite == nil {
		return ""
	}
	if _, ok := s.o.Suite.Managed(slug); !ok {
		return ""
	}
	return s.o.Suite.BundledLabel(slug, label)
}
