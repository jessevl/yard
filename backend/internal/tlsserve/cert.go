// @file cert.go
// @description Yard's own self-signed certificate for the :7443 listener: created on first start, kept in <data root>/tls/.
// Used by: internal/server.
//
// :7443 is how people reach a fresh box before the proxy and its local CA exist, and how they get back in when the
// proxy is broken. Nothing can vouch for a certificate at that point, so it is self-signed and long-lived, and its
// SHA-256 fingerprint is printed at install so people can compare it with what the browser shows. Keeping the same
// certificate across restarts keeps that fingerprint meaningful; it is only replaced when it is missing, unreadable,
// or close to expiry.
package tlsserve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// CertFile and KeyFile are the names inside the TLS directory.
	CertFile = "cert.pem"
	KeyFile  = "key.pem"

	// validity is ten years: the certificate is pinned by eye (its fingerprint), so rotating it would only teach
	// people to click through a changed one.
	validity = 10 * 365 * 24 * time.Hour
	// renewBefore replaces a certificate this close to expiry at the next start.
	renewBefore = 30 * 24 * time.Hour
)

// Names are what the certificate is valid for.
type Names struct {
	DNS []string
	IPs []net.IP
}

// Cert is a loaded or new certificate with what people need to check it.
type Cert struct {
	TLS tls.Certificate
	// Fingerprint is the SHA-256 of the DER certificate as colon-separated upper-case hex, the way browsers show it.
	Fingerprint string
	// Created is true when this start made the certificate (first start, or the old one was unusable).
	Created bool
	// Replaced says why an existing certificate was replaced; empty when it was loaded or there was none.
	Replaced string
}

// LoadOrCreate returns the certificate in dir, creating it for names when there is none or it can't be used.
func LoadOrCreate(dir string, names Names, now time.Time) (Cert, error) {
	certPath, keyPath := filepath.Join(dir, CertFile), filepath.Join(dir, KeyFile)
	pair, err := load(certPath, keyPath, now)
	if err == nil {
		return Cert{TLS: pair, Fingerprint: Fingerprint(pair.Certificate[0])}, nil
	}
	replaced := ""
	if !errors.Is(err, os.ErrNotExist) {
		replaced = err.Error()
	}

	certPEM, keyPEM, err := Generate(names, now)
	if err != nil {
		return Cert{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Cert{}, fmt.Errorf("create %s: %w", dir, err)
	}
	// The key goes first: a cert without its key is unusable, a stray key is just replaced next time.
	if err := writeFile(keyPath, keyPEM, 0o600); err != nil {
		return Cert{}, err
	}
	if err := writeFile(certPath, certPEM, 0o644); err != nil {
		return Cert{}, err
	}
	pair, err = tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Cert{}, fmt.Errorf("load new certificate: %w", err)
	}
	return Cert{TLS: pair, Fingerprint: Fingerprint(pair.Certificate[0]), Created: true, Replaced: replaced}, nil
}

// load reads the pair and checks it is still worth using. A missing file returns an error wrapping os.ErrNotExist.
func load(certPath, keyPath string, now time.Time) (tls.Certificate, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("read %s: %w", certPath, err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("read %s: %w", keyPath, err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("certificate and key don't load: %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("certificate doesn't parse: %v", err)
	}
	if now.Add(renewBefore).After(leaf.NotAfter) {
		return tls.Certificate{}, fmt.Errorf("certificate expires %s", leaf.NotAfter.Format(time.DateOnly))
	}
	pair.Leaf = leaf
	return pair, nil
}

// Generate makes a self-signed ECDSA P-256 certificate for names, valid for ten years from now, as PEM.
func Generate(names Names, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, fmt.Errorf("generate serial: %w", err)
	}
	commonName := "Yard"
	if len(names.DNS) > 0 {
		commonName = names.DNS[0]
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName, Organization: []string{"Yard"}},
		// An hour back absorbs a clock that is a little behind on the device opening the page.
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(validity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              names.DNS,
		IPAddresses:           names.IPs,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("create certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("encode key: %w", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// Fingerprint formats the SHA-256 of a DER certificate as AB:CD:…, which is how browsers display it.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	var b strings.Builder
	for i, c := range sum {
		if i > 0 {
			b.WriteByte(':')
		}
		fmt.Fprintf(&b, "%02X", c)
	}
	return b.String()
}

// writeFile replaces path atomically with data at mode perm, so a crash never leaves half a key.
func writeFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// LocalNames are the names a browser on the LAN may use for this box: its host name, <host>.local, localhost, and
// every address on its interfaces. In the container these are the host's, because it shares the host's network
// namespace.
func LocalNames() Names {
	host, _ := os.Hostname()
	addrs, _ := net.InterfaceAddrs()
	return namesFor(host, addrs)
}

// namesFor builds Names from a host name and interface addresses; split out so tests don't depend on the machine.
func namesFor(host string, addrs []net.Addr) Names {
	var n Names
	seen := map[string]bool{}
	addDNS := func(name string) {
		name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		n.DNS = append(n.DNS, name)
	}
	short, _, _ := strings.Cut(host, ".")
	addDNS(short)
	if short != "" && short != "localhost" {
		addDNS(short + ".local")
	}
	if host != short {
		addDNS(host)
	}
	addDNS("localhost")

	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipNet.IP
		// fe80:: addresses need a zone that browsers can't put in a URL, so they're of no use here.
		if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		if seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		n.IPs = append(n.IPs, ip)
	}
	if !seen["127.0.0.1"] {
		n.IPs = append(n.IPs, net.IPv4(127, 0, 0, 1).To4())
	}
	return n
}
