// @file certs_test.go
// @description Tests of the public routes' certificates: the pure leaf parser on a committed PEM, and the endpoint on a temporary proxy data directory with one certificate and one missing.
package network

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseLeaf(t *testing.T) {
	data, err := os.ReadFile("testdata/leaf.pem")
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := parseLeaf(data)
	if err != nil {
		t.Fatal(err)
	}
	if leaf.Issuer != "Yard Test CA" ||
		!leaf.NotBefore.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) ||
		!leaf.NotAfter.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("leaf = %+v", leaf)
	}
	if _, err := parseLeaf([]byte("not a certificate")); err == nil {
		t.Error("garbage parsed")
	}
}

// An issuer without a common name is named by its first organisation.
func TestParseLeafFallsBackToTheOrganisation(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Org CA", "Second"}},
		NotBefore: time.Unix(1_700_000_000, 0), NotAfter: time.Unix(1_800_000_000, 0),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := parseLeaf(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	if err != nil || leaf.Issuer != "Org CA" {
		t.Errorf("leaf = %+v, %v", leaf, err)
	}
}

func TestCertificatesEndpoint(t *testing.T) {
	certs := t.TempDir()
	pemData, err := os.ReadFile("testdata/leaf.pem")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(certs, "acme-v02.api.letsencrypt.org-directory", "vault.example.net")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vault.example.net.crt"), pemData, 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(o *Options) { o.CertsDir = certs })
	checked := Checklist{AppLogin: true, AdminBlocked: true}
	for _, in := range []RouteInput{
		{Host: "vault.example.net", Target: "host:8222", Public: true, Checklist: checked},
		{Host: "blog.example.net", Target: "host:2368", Public: true, Checklist: checked},
		h.immichRoute(), // home only: not listed
	} {
		if rec := h.do("POST", "/api/yard/routes", h.adminTok, in); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", in.Host, rec.Code, rec.Body)
		}
	}
	rec := h.do("GET", "/api/yard/network/certificates", h.adminTok, nil)
	var got struct {
		Certificates []RouteCertificate `json:"certificates"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	want := []RouteCertificate{
		{Domain: "blog.example.net"},
		{Domain: "vault.example.net", Issuer: "Yard Test CA", NotBefore: "2026-10-01T00:00:00Z", NotAfter: "2027-01-01T00:00:00Z"},
	}
	if len(got.Certificates) != 2 || got.Certificates[0] != want[0] || got.Certificates[1] != want[1] {
		t.Errorf("certificates = %+v", got.Certificates)
	}
	if rec := h.do("GET", "/api/yard/network/certificates", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
	if rec := h.do("GET", "/api/yard/network/certificates", h.sharesTk, nil); rec.Code != http.StatusForbidden {
		t.Errorf("as shares: %d", rec.Code)
	}
}
