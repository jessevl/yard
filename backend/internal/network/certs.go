// @file certs.go
// @description The certificates the proxy holds for Yard's public routes (GET /api/yard/network/certificates): who issued each, from when and until when. Only the certificate is read, from the proxy's data directory; its keys are never opened.
// Used by: api.go.
//
// The pictures of the gate (a certificate light, "Valid until ...") need dates, and the routes list does not carry
// them. Caddy stores each certificate at <certs>/<issuer folder>/<domain>/<domain>.crt, so the issuer folder is globbed.
package network

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
)

// CertsDir is where Caddy keeps the certificates it has obtained, relative to the proxy's data directory.
const CertsDir = "caddy/certificates"

// Leaf is what a certificate says about itself.
type Leaf struct {
	Issuer    string
	NotBefore time.Time
	NotAfter  time.Time
}

// RouteCertificate is one public route's certificate. The dates are RFC 3339 in UTC, empty while the proxy has none.
type RouteCertificate struct {
	Domain    string `json:"domain"`
	Issuer    string `json:"issuer"`
	NotBefore string `json:"notBefore"`
	NotAfter  string `json:"notAfter"`
}

// parseLeaf reads the first certificate of a PEM file. The issuer is its common name, else its first organisation.
func parseLeaf(data []byte) (Leaf, error) {
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return Leaf{}, fmt.Errorf("no certificate in the file")
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return Leaf{}, fmt.Errorf("parse certificate: %w", err)
		}
		issuer := cert.Issuer.CommonName
		if issuer == "" && len(cert.Issuer.Organization) > 0 {
			issuer = cert.Issuer.Organization[0]
		}
		return Leaf{Issuer: issuer, NotBefore: cert.NotBefore.UTC(), NotAfter: cert.NotAfter.UTC()}, nil
	}
}

// Certificates lists a certificate for each public route, sorted by domain. A route without a readable certificate
// is listed with an empty issuer and dates, so the screen can say "no certificate yet".
func (s *Service) Certificates() ([]RouteCertificate, error) {
	recs, err := s.app.FindRecordsByFilter("routes", "public = true", "host", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list public routes: %w", err)
	}
	out := make([]RouteCertificate, 0, len(recs))
	for _, r := range recs {
		domain := r.GetString("host")
		c := RouteCertificate{Domain: domain}
		if leaf, ok := s.leafOf(domain); ok {
			c.Issuer = leaf.Issuer
			c.NotBefore = leaf.NotBefore.Format(time.RFC3339)
			c.NotAfter = leaf.NotAfter.Format(time.RFC3339)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out, nil
}

// leafOf finds the domain's certificate under any issuer folder; the newest NotAfter wins when there are several.
func (s *Service) leafOf(domain string) (Leaf, bool) {
	if s.opts.CertsDir == "" || domain == "" || filepath.Base(domain) != domain {
		return Leaf{}, false
	}
	files, _ := filepath.Glob(filepath.Join(s.opts.CertsDir, "*", domain, domain+".crt"))
	var best Leaf
	found := false
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		leaf, err := parseLeaf(data)
		if err != nil {
			continue
		}
		if !found || leaf.NotAfter.After(best.NotAfter) {
			best, found = leaf, true
		}
	}
	return best, found
}

func (s *Service) certificatesHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	list, err := s.Certificates()
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"certificates": list})
}
