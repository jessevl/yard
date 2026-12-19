// @file tlsserve_test.go
// @description Tests the self-signed certificate (key type, names, validity, file modes, reuse and replacement) and the HTTPS listener.
package tlsserve

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"testing"
	"time"
)

var now = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

func testNames() Names {
	return Names{DNS: []string{"orchard", "orchard.local", "localhost"}, IPs: []net.IP{net.ParseIP("192.168.1.20").To4(), net.ParseIP("127.0.0.1").To4()}}
}

func leaf(t *testing.T, c Cert) *x509.Certificate {
	t.Helper()
	cert, err := x509.ParseCertificate(c.TLS.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestCreateCertificate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	c, err := LoadOrCreate(dir, testNames(), now)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Created || c.Replaced != "" {
		t.Fatalf("first start must create without replacing: %+v", c)
	}
	cert := leaf(t, c)
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		t.Fatalf("want an ECDSA P-256 key, got %T", cert.PublicKey)
	}
	if !slices.Equal(cert.DNSNames, []string{"orchard", "orchard.local", "localhost"}) {
		t.Errorf("DNS names %v", cert.DNSNames)
	}
	if len(cert.IPAddresses) != 2 || !cert.IPAddresses[0].Equal(net.ParseIP("192.168.1.20")) {
		t.Errorf("IP addresses %v", cert.IPAddresses)
	}
	if years := cert.NotAfter.Sub(now).Hours() / 24 / 365; years < 9.99 || years > 10.01 {
		t.Errorf("valid for %.2f years, want 10", years)
	}
	if cert.IsCA || !slices.Contains(cert.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
		t.Errorf("want a server certificate, not a CA: IsCA=%v ExtKeyUsage=%v", cert.IsCA, cert.ExtKeyUsage)
	}
	// It is self-signed: it verifies against itself for each of its names.
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	for _, name := range []string{"orchard.local", "192.168.1.20"} {
		if _, err := cert.Verify(x509.VerifyOptions{DNSName: name, Roots: pool, CurrentTime: now}); err != nil {
			t.Errorf("verify for %s: %v", name, err)
		}
	}
	if !regexp.MustCompile(`^([0-9A-F]{2}:){31}[0-9A-F]{2}$`).MatchString(c.Fingerprint) {
		t.Errorf("fingerprint %q is not colon-separated SHA-256 hex", c.Fingerprint)
	}

	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{KeyFile: 0o600, CertFile: 0o644} {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s has mode %o, want %o", name, info.Mode().Perm(), want)
			}
		}
		if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
			t.Errorf("tls dir has mode %o, want 700", info.Mode().Perm())
		}
	}
}

func TestLoadKeepsCertificate(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadOrCreate(dir, testNames(), now)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, CertFile))
	// A year later, on a box whose address changed: the same certificate, so the fingerprint people noted still holds.
	second, err := LoadOrCreate(dir, Names{DNS: []string{"other"}}, now.AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, CertFile))
	if second.Created || second.Fingerprint != first.Fingerprint || !bytes.Equal(before, after) {
		t.Fatalf("certificate was replaced on a normal restart")
	}
}

func TestReplacesUnusableCertificate(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"key missing": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, KeyFile)); err != nil {
				t.Fatal(err)
			}
		},
		"garbage": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, CertFile), []byte("not a certificate"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			first, err := LoadOrCreate(dir, testNames(), now)
			if err != nil {
				t.Fatal(err)
			}
			damage(t, dir)
			second, err := LoadOrCreate(dir, testNames(), now)
			if err != nil {
				t.Fatal(err)
			}
			if !second.Created || second.Fingerprint == first.Fingerprint {
				t.Fatalf("want a new certificate, got %+v", second)
			}
		})
	}
}

func TestRenewsNearExpiry(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadOrCreate(dir, testNames(), now)
	if err != nil {
		t.Fatal(err)
	}
	later := leaf(t, first).NotAfter.Add(-7 * 24 * time.Hour)
	second, err := LoadOrCreate(dir, testNames(), later)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Created || second.Replaced == "" {
		t.Fatalf("a certificate a week from expiry must be replaced: %+v", second)
	}
}

func TestNamesFor(t *testing.T) {
	addr := func(cidr string) net.Addr {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	got := namesFor("Orchard.lan", []net.Addr{
		addr("127.0.0.1/8"), addr("192.168.1.20/24"), addr("fe80::1/64"), addr("2001:db8::20/64"), addr("192.168.1.20/24"),
	})
	if !slices.Equal(got.DNS, []string{"orchard", "orchard.local", "orchard.lan", "localhost"}) {
		t.Errorf("DNS %v", got.DNS)
	}
	var ips []string
	for _, ip := range got.IPs {
		ips = append(ips, ip.String())
	}
	if !slices.Equal(ips, []string{"127.0.0.1", "192.168.1.20", "2001:db8::20"}) {
		t.Errorf("IPs %v (link-local and duplicates must be left out)", ips)
	}

	// Without a host name or addresses, it still covers localhost.
	bare := namesFor("", nil)
	if !slices.Equal(bare.DNS, []string{"localhost"}) || len(bare.IPs) != 1 || bare.IPs[0].String() != "127.0.0.1" {
		t.Errorf("bare names %+v", bare)
	}
}

func TestListenServesHandlerOverTLS(t *testing.T) {
	c, err := LoadOrCreate(t.TempDir(), testNames(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "yard over tls") })
	srv, err := Listen("127.0.0.1:0", handler, c.TLS, nil)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(leaf(t, c))
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost"}}}
	resp, err := client.Get("https://" + srv.Addr() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "yard over tls" {
		t.Fatalf("body %q", body)
	}
	if resp.TLS == nil || Fingerprint(resp.TLS.PeerCertificates[0].Raw) != c.Fingerprint {
		t.Fatal("served a different certificate")
	}

	// A taken port fails at once.
	if _, err := Listen(srv.Addr(), handler, c.TLS, nil); err == nil {
		t.Error("binding a taken port must fail")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get("https://" + srv.Addr() + "/"); err == nil {
		t.Error("server still answers after shutdown")
	}
}
