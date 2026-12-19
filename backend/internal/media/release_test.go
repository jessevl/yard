// @file release_test.go
// @description The release chooser against golden tag lists and dates, and the setup against a fake registry: a newer tag, a registry that is down, releases that are all too new.
package media

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"yard/internal/updates"
)

type fakeReleases struct {
	tags    []string
	created map[string]time.Time
	err     error
}

func (f *fakeReleases) Tags(context.Context, updates.Ref) ([]string, error) { return f.tags, f.err }
func (f *fakeReleases) Created(_ context.Context, r updates.Ref) (time.Time, error) {
	if at, ok := f.created[r.Tag]; ok {
		return at, nil
	}
	return time.Time{}, errors.New("no date")
}

var now = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func ago(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }

func TestChooseTag(t *testing.T) {
	sonarrTags := []string{
		"latest", "develop", "4.0.20.3014-ls1", "4.0.21.3100-ls5", "4.0.21.3100-ls6", "4.0.22.3200-ls9", "4.0.22.3200-ls10",
		"version-4.0.22.3200", "develop-4.0.23.1-ls1", "4.0.23.3300-ls1-rc", "5.0.0.1-ls1", "4.0.19.2900-ls80", "garbage",
	}
	dates := map[string]time.Time{
		"4.0.22.3200-ls10": ago(3), "4.0.22.3200-ls9": ago(10), "4.0.21.3100-ls6": ago(16), "4.0.21.3100-ls5": ago(30),
		"5.0.0.1-ls1": ago(60),
	}
	cases := []struct {
		name, bundled string
		tags          []string
		dates         map[string]time.Time
		want          string
		asked         int
	}{
		{"newest at least 14 days old, skipping the newer ones", "4.0.20.3014-ls1", sonarrTags, dates, "4.0.21.3100-ls6", 3},
		{"all too new", "4.0.20.3014-ls1", sonarrTags, map[string]time.Time{"4.0.22.3200-ls10": ago(3), "4.0.22.3200-ls9": ago(5), "4.0.21.3100-ls6": ago(13), "4.0.21.3100-ls5": ago(1)}, "4.0.20.3014-ls1", 4},
		{"exactly 14 days counts", "4.0.20.3014-ls1", []string{"4.0.21.3100-ls5"}, map[string]time.Time{"4.0.21.3100-ls5": ago(14)}, "4.0.21.3100-ls5", 1},
		{"never below the bundled tag", "4.0.22.3200-ls9", sonarrTags, dates, "4.0.22.3200-ls9", 1},
		{"the major version is capped", "4.0.20.3014-ls1", []string{"5.0.0.1-ls1", "6.1.0.1-ls1"}, dates, "4.0.20.3014-ls1", 0},
		{"no tags", "4.0.20.3014-ls1", nil, nil, "4.0.20.3014-ls1", 0},
		{"seerr: v-prefixed, no pre-releases", "v3.5.1", []string{"v3.5.2", "v3.6.0-rc.1", "v3.5.3-beta", "v3.4.9", "v4.0.0", "sha-abc", "latest"},
			map[string]time.Time{"v3.5.2": ago(20)}, "v3.5.2", 1},
		{"jellyfin: date-like parts compare as numbers", "12.4.20261026-211555", []string{"12.4.20261110-90000", "12.4.20261026-211555", "12.4.20261026-9", "10.11.2", "12.5.20261112-1"},
			map[string]time.Time{"12.5.20261112-1": ago(1), "12.4.20261110-90000": ago(20)}, "12.4.20261110-90000", 2},
		{"a double-digit build beats a single-digit one", "4.0.20.3014-ls1", []string{"4.0.21.3100-ls9", "4.0.21.3100-ls10"}, map[string]time.Time{"4.0.21.3100-ls10": ago(30)}, "4.0.21.3100-ls10", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var asked int
			got, err := chooseTag(c.bundled, c.tags, now, func(tag string) (time.Time, error) {
				asked++
				at, ok := c.dates[tag]
				if !ok {
					return time.Time{}, errors.New("unexpected lookup of " + tag)
				}
				return at, nil
			})
			if err != nil || got != c.want {
				t.Errorf("chooseTag = %q, %v; want %q", got, err, c.want)
			}
			if asked != c.asked {
				t.Errorf("dates read = %d, want %d", asked, c.asked)
			}
		})
	}
}

func TestChooseTagStopsOnAMissingDate(t *testing.T) {
	got, err := chooseTag("4.0.20.3014-ls1", []string{"4.0.21.3100-ls5", "4.0.21.3100-ls4"}, now, func(string) (time.Time, error) {
		return time.Time{}, errors.New("no date")
	})
	if got != "4.0.20.3014-ls1" || err == nil {
		t.Errorf("chooseTag = %q, %v; want the bundled tag and an error", got, err)
	}
}

func TestChooseTagLooksUpAtMostFifteen(t *testing.T) {
	var tags []string
	for i := 1; i <= 40; i++ {
		tags = append(tags, "4.0.21.3100-ls"+itoa(i))
	}
	var asked int
	got, _ := chooseTag("4.0.20.3014-ls1", tags, now, func(string) (time.Time, error) { asked++; return ago(1), nil })
	if got != "4.0.20.3014-ls1" || asked != maxLookups {
		t.Errorf("got %q after %d lookups", got, asked)
	}
}

func composeOf(t *testing.T, h *harness, id string) string {
	t.Helper()
	text, err := h.dep.ComposeText(id)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestSetupTakesTheNewestReleaseOldEnough(t *testing.T) {
	h := newHarness(t)
	h.rel.tags = []string{"latest", "5.1.3-ls278", "5.1.4-ls280", "5.1.5-ls285", "6.0.0-ls1"}
	h.rel.created = map[string]time.Time{
		"5.1.5-ls285": time.Now().Add(-2 * 24 * time.Hour),
		"5.1.4-ls280": time.Now().Add(-20 * 24 * time.Hour),
	}
	h.setup(t, "sabnzbd")
	text := composeOf(t, h, "sabnzbd")
	if !strings.Contains(text, "image: lscr.io/linuxserver/sabnzbd:5.1.4-ls280\n") {
		t.Errorf("compose does not name the chosen tag:\n%s", text)
	}
}

func TestSetupKeepsTheBundledTagWhenTheRegistryIsDown(t *testing.T) {
	h := newHarness(t)
	h.rel.err = errors.New("registry down")
	h.setup(t, "sabnzbd")
	if text := composeOf(t, h, "sabnzbd"); !strings.Contains(text, "image: lscr.io/linuxserver/sabnzbd:5.1.3-ls278\n") {
		t.Errorf("compose is not on the bundled tag:\n%s", text)
	}
}

func TestSetupKeepsTheBundledTagWhenEverythingIsTooNew(t *testing.T) {
	h := newHarness(t)
	h.rel.tags = []string{"5.1.4-ls280", "5.1.5-ls285"}
	h.rel.created = map[string]time.Time{"5.1.4-ls280": time.Now().Add(-24 * time.Hour), "5.1.5-ls285": time.Now()}
	h.setup(t, "sabnzbd")
	if text := composeOf(t, h, "sabnzbd"); !strings.Contains(text, "sabnzbd:5.1.3-ls278\n") {
		t.Errorf("compose is not on the bundled tag:\n%s", text)
	}
}
