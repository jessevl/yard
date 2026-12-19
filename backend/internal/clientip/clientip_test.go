// @file clientip_test.go
// @description Tests for the public-address rule and for reading the client address behind the proxy.
package clientip

import (
	"net/http/httptest"

	"testing"
)

func TestIsPublic(t *testing.T) {
	cases := map[string]bool{
		"192.168.1.20": false, "10.1.2.3": false, "172.16.0.9": false, "172.32.0.1": true,
		"127.0.0.1": false, "::1": false, "100.64.0.1": false, "100.127.255.254": false, "100.128.0.1": true,
		"169.254.1.1": false, "fd7a:115c:a1e0::1": false, "fe80::1": false, "fd12::1": false,
		"8.8.8.8": true, "2606:4700::1111": true, "::ffff:192.168.1.5": false, "::ffff:8.8.8.8": true,
		"": true, "not-an-ip": true,
	}
	for addr, want := range cases {
		if got := IsPublic(addr); got != want {
			t.Errorf("IsPublic(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestClientAddrTrustsForwardedForOnlyFromLoopback(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	if got := ClientAddr(r); got != "203.0.113.9" {
		t.Errorf("behind the proxy: %q", got)
	}
	r.RemoteAddr = "192.168.1.9:5555"
	if got := ClientAddr(r); got != "192.168.1.9" {
		t.Errorf("header from a LAN peer must be ignored: %q", got)
	}
	r.RemoteAddr = "[::1]:5555"
	r.Header.Del("X-Forwarded-For")
	if got := ClientAddr(r); got != "::1" {
		t.Errorf("no header: %q", got)
	}
}
