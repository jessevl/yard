// @file ca.go
// @description Yard's local certificate authority: its root certificate for download and the per-platform steps to trust it.
// Used by: api.go.
//
// The root comes from the file Caddy keeps in its data directory (so it is available even while the proxy restarts)
// or, failing that, from Caddy's admin API. Only the certificate is ever read; the CA's private key stays in Caddy's
// data directory and is never touched.
package network

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"time"
)

// CAInfo describes the root certificate.
type CAInfo struct {
	Subject   string    `json:"subject"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	// SHA256 is the fingerprint, upper-case hex pairs separated by colons, as operating systems show it.
	SHA256 string `json:"sha256"`
	// File is the download's file name.
	File string `json:"file"`
}

// CARootFile is where Caddy keeps the local CA's root certificate, relative to the proxy's data directory.
const CARootFile = "caddy/pki/authorities/local/root.crt"

// RootPEM returns the root certificate in PEM form and what it says about itself.
func (s *Service) RootPEM(ctx context.Context) ([]byte, CAInfo, error) {
	var data []byte
	if s.opts.CARoot != "" {
		data, _ = os.ReadFile(s.opts.CARoot)
	}
	if len(data) == 0 {
		var err error
		if data, err = s.opts.Admin.RootCertificate(ctx); err != nil {
			return nil, CAInfo{}, fmt.Errorf("the local CA has not been created yet (add a route or open Yard through the proxy first): %w", err)
		}
	}
	info, err := parseRoot(data)
	if err != nil {
		return nil, CAInfo{}, err
	}
	return data, info, nil
}

func parseRoot(data []byte) (CAInfo, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return CAInfo{}, fmt.Errorf("the root certificate is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return CAInfo{}, fmt.Errorf("parse root certificate: %w", err)
	}
	if !cert.IsCA {
		return CAInfo{}, fmt.Errorf("the root certificate is not a CA")
	}
	sum := sha256.Sum256(cert.Raw)
	hexed := strings.ToUpper(hex.EncodeToString(sum[:]))
	var pairs []string
	for i := 0; i < len(hexed); i += 2 {
		pairs = append(pairs, hexed[i:i+2])
	}
	return CAInfo{
		Subject: cert.Subject.CommonName, NotBefore: cert.NotBefore.UTC(), NotAfter: cert.NotAfter.UTC(),
		SHA256: strings.Join(pairs, ":"), File: "yard-local-ca.crt",
	}, nil
}

// TrustPlatform is how to trust the root on one kind of device.
type TrustPlatform struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Steps []string `json:"steps"`
}

// TrustPlatforms are the "trust it on your devices" instructions.
var TrustPlatforms = []TrustPlatform{
	{ID: "mac", Name: "Mac", Steps: []string{
		"Download the certificate and open it. Keychain Access adds it to the login keychain.",
		"In Keychain Access, find \"Yard local CA\", open it and expand Trust.",
		"Set \"When using this certificate\" to Always Trust, then close the window and enter your password.",
	}},
	{ID: "windows", Name: "Windows", Steps: []string{
		"Download the certificate, right-click it and choose Install Certificate.",
		"Choose Local Machine, then \"Place all certificates in the following store\" and pick Trusted Root Certification Authorities.",
		"Finish the wizard and restart your browser. Firefox keeps its own list: turn on security.enterprise_roots.enabled in about:config.",
	}},
	{ID: "ios", Name: "iPhone and iPad", Steps: []string{
		"Open the download in Safari and allow the profile to download.",
		"Open Settings, tap \"Profile Downloaded\" and install it.",
		"Then go to Settings > General > About > Certificate Trust Settings and switch on full trust for \"Yard local CA\".",
	}},
	{ID: "android", Name: "Android", Steps: []string{
		"Download the certificate.",
		"Open Settings > Security > Encryption and credentials > Install a certificate > CA certificate and pick the file.",
		"Chrome trusts it at once. Some apps ignore user-installed certificates; use the Tailscale name for those.",
	}},
	{ID: "linux", Name: "Linux", Steps: []string{
		"Copy the certificate to /usr/local/share/ca-certificates/yard-local-ca.crt.",
		"Run sudo update-ca-certificates.",
		"Chrome and Firefox keep their own stores: import the file under Settings > Certificates > Authorities.",
	}},
}
