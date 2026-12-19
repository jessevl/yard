// @file publicip_test.go
// @description Tests of the public IPv4 read from `tailscale netcheck`: the exact argv, the JSON field, and the cases where Tailscale gives no answer.
package remote

import (
	"context"
	"reflect"
	"testing"

	"yard/internal/hostexec"
)

func TestPublicIPv4FromNetcheck(t *testing.T) {
	h := newHarness(t, osUbuntu)
	ctx := context.Background()
	if _, ok := h.svc.PublicIPv4(ctx); ok {
		t.Error("an address without a daemon")
	}
	h.api.Set(APIStatus{BackendState: StateNeedsLogin})
	if _, ok := h.svc.PublicIPv4(ctx); ok {
		t.Error("an address while signed out")
	}
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{}})
	if _, ok := h.svc.PublicIPv4(ctx); ok {
		t.Error("an address although netcheck failed")
	}
	h.exec.On(hostexec.Answer{Stdout: `{"UDP":true,"IPv4":true,"GlobalV4":"203.0.113.7:41641","GlobalV6":"","PreferredDERP":2}`}, "tailscale", "netcheck", "--format=json")
	a, ok := h.svc.PublicIPv4(ctx)
	if !ok || a.String() != "203.0.113.7" {
		t.Fatalf("got %v %v", a, ok)
	}
	var argv []string
	for _, c := range h.exec.Calls() {
		if c.Name == "tailscale" {
			argv = c.Args
		}
	}
	if want := []string{"netcheck", "--format=json"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("argv %v, want %v", argv, want)
	}
}

func TestParseNetcheck(t *testing.T) {
	for in, want := range map[string]string{
		`{"GlobalV4":"198.51.100.2:9"}`:  "198.51.100.2",
		`{"GlobalV4":"198.51.100.3"}`:    "198.51.100.3",
		`{"GlobalV4":""}`:                "",
		`{"GlobalV6":"[2001:db8::1]:1"}`: "",
		`{"GlobalV4":"[2001:db8::1]:1"}`: "",
		`not json`:                       "",
	} {
		a, ok := parseNetcheck([]byte(in))
		if (want == "") == ok || (ok && a.String() != want) {
			t.Errorf("%s: %v %v, want %q", in, a, ok, want)
		}
	}
}
