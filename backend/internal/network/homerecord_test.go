package network

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/libdns/infomaniak"
)

// ikZone stands in for Infomaniak's API with one zone, example.com: like the real one, a POST always adds a record.
type ikZone struct {
	recs       []infomaniak.IkRecord
	next       int
	posts      int
	failDelete bool
}

func (z *ikZone) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	answer := func(data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"result": "success", "data": data})
	}
	switch {
	case r.URL.Host != "api.infomaniak.com":
		return nil, errors.New("unexpected request to " + r.URL.Host)
	case strings.HasSuffix(r.URL.Path, "/zones"):
		answer([]infomaniak.IkZone{{Fqdn: "example.com"}})
	case r.Method == http.MethodGet:
		answer(z.recs)
	case r.Method == http.MethodPost:
		var rec infomaniak.IkRecord
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &rec); err != nil {
			return nil, err
		}
		z.next++
		z.posts++
		rec.ID = 100 + z.next
		z.recs = append(z.recs, rec)
		answer(rec)
	case r.Method == http.MethodDelete && z.failDelete:
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"result": "error", "error": "no"})
	case r.Method == http.MethodDelete:
		id, _ := strconv.Atoi(path.Base(r.URL.Path))
		z.recs = slices.DeleteFunc(z.recs, func(x infomaniak.IkRecord) bool { return x.ID == id })
		answer(true)
	default:
		return nil, errors.New("unexpected " + r.Method + " " + r.URL.Path)
	}
	return w.Result(), nil
}

// wildcard lists the addresses of *.home.example.com.
func (z *ikZone) wildcard() string {
	var out []string
	for _, r := range z.recs {
		if r.Source == "*.home" && r.Type == "A" {
			out = append(out, r.Target)
		}
	}
	return strings.Join(out, ",")
}

// The real Infomaniak provider, whose SetRecords leaves the old address beside the new one: a server whose
// address changes must not go on answering with both.
func TestWriteAddressLeavesNoOldAddress(t *testing.T) {
	others := []infomaniak.IkRecord{
		{ID: 1, Type: "A", Source: "www", Target: "192.168.1.40", TtlInSec: 300},
		{ID: 2, Type: "TXT", Source: "*.home", Target: "keep", TtlInSec: 300},
		{ID: 3, Type: "A", Source: "home", Target: "192.168.1.40", TtlInSec: 300},
	}
	a := func(id int, ip string) infomaniak.IkRecord {
		return infomaniak.IkRecord{ID: id, Type: "A", Source: "*.home", Target: ip, TtlInSec: 300}
	}
	for name, c := range map[string]struct {
		have  []infomaniak.IkRecord
		posts int
	}{
		"no record yet":              {nil, 1},
		"the address changed":        {[]infomaniak.IkRecord{a(10, "192.168.1.40")}, 1},
		"an old one was left behind": {[]infomaniak.IkRecord{a(10, "192.168.1.40"), a(11, "192.168.1.42")}, 1},
		"already right":              {[]infomaniak.IkRecord{a(10, "192.168.1.42")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			z := &ikZone{recs: append(slices.Clone(others), c.have...)}
			useInfomaniak(t, z)
			if err := writeAddress(context.Background(), &infomaniak.Provider{APIToken: "t"}, RecordTarget{Zone: "example.com", Name: "*.home"}, netip.MustParseAddr("192.168.1.42")); err != nil {
				t.Fatal(err)
			}
			if got := z.wildcard(); got != "192.168.1.42" {
				t.Errorf("addresses of *.home: %q, want only 192.168.1.42", got)
			}
			if z.posts != c.posts {
				t.Errorf("records written: %d, want %d", z.posts, c.posts)
			}
			if !slices.EqualFunc(z.recs[:len(others)], others, func(x, y infomaniak.IkRecord) bool { return x.ID == y.ID }) {
				t.Errorf("another record was touched: %+v", z.recs)
			}
		})
	}
}

// An old address that cannot be removed is an error (shown, and retried), never a second address beside it.
func TestWriteAddressReportsAnOldAddressItCannotRemove(t *testing.T) {
	z := &ikZone{failDelete: true, recs: []infomaniak.IkRecord{{ID: 10, Type: "A", Source: "*.home", Target: "192.168.1.40", TtlInSec: 300}}}
	useInfomaniak(t, z)
	err := writeAddress(context.Background(), &infomaniak.Provider{APIToken: "t"}, RecordTarget{Zone: "example.com", Name: "*.home"}, netip.MustParseAddr("192.168.1.42"))
	if err == nil || !strings.Contains(err.Error(), "remove the old address") {
		t.Errorf("error %v", err)
	}
	if got := z.wildcard(); got != "192.168.1.40" {
		t.Errorf("addresses of *.home: %q", got)
	}
}

// useInfomaniak sends the library's requests (it uses http.DefaultClient) to z for one test.
func useInfomaniak(t *testing.T, z *ikZone) {
	t.Helper()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = z
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}
