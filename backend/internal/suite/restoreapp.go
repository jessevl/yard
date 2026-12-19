// @file restoreapp.go
// @description Yard's calls to a suite app for "Back into <app>": the app's name when Yard manages it, and one generic call to its suite routes (`/api/suite/info`, `/api/suite/restore/...`) with the push key, on 127.0.0.1 and the app's own port only, never through a public name. What the calls mean is the backups package's business; this is only the keyed, loopback transport.
// Used by: internal/server (as backups' SuiteApps).
package suite

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jessevl/frameer/go/suitetoken"
	"go.yaml.in/yaml/v3"
)

// Managed says whether slug is a suite app Yard manages (it has a push key) and what it is called.
func (s *Service) Managed(slug string) (string, bool) {
	a, ok := Find(slug)
	if !ok {
		return "", false
	}
	if _, err := s.deploy.Secret(a.ID, a.suiteSecretVar()); err != nil {
		return "", false
	}
	return a.Name, true
}

// Do makes one call to the app's own port with the push key. target is a path and query that must start with
// "/api/suite/". The body is streamed (size is its length, or -1 when unknown); at most limit bytes of the answer are
// read. There is no overall timeout: ctx decides. The app's address and the key never appear in an error.
func (s *Service) Do(ctx context.Context, slug, method, target string, body io.Reader, size int64, limit int64) (int, []byte, error) {
	a, ok := Find(slug)
	if !ok {
		return 0, nil, fmt.Errorf("%s is not a suite app", slug)
	}
	if !strings.HasPrefix(target, "/api/suite/") || strings.ContainsAny(target, "\r\n\x00 ") {
		return 0, nil, fmt.Errorf("refusing to call %q", target)
	}
	secret, err := s.deploy.Secret(a.ID, a.suiteSecretVar())
	if err != nil {
		return 0, nil, fmt.Errorf("%s has no suite secret yet", a.Name)
	}
	keys, err := suitetoken.Derive(secret)
	if err != nil {
		return 0, nil, err
	}
	key := keys.Push
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", s.port(a), target), body)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.ContentLength = size
		if size == 0 {
			req.Body = http.NoBody
		}
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	req.Header.Set("Authorization", "Suite "+key)
	c := loopbackClient()
	c.Timeout = 0
	res, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, fmt.Errorf("%s did not answer", a.Name)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, limit))
	return res.StatusCode, raw, nil
}

// BundledLabel returns the value of a label in the compose file Yard ships for a bundled app (any of its services), or
// "". Containers of an app installed before a label existed lack it; backups falls back to this.
func (s *Service) BundledLabel(slug, label string) string {
	a, ok := Find(slug)
	if !ok {
		return ""
	}
	return bundledLabel(a, label)
}

func bundledLabel(a App, label string) string {
	text, err := a.Compose()
	if err != nil {
		return ""
	}
	var f struct {
		Services map[string]struct {
			Labels map[string]any `yaml:"labels"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(text), &f) != nil {
		return ""
	}
	for _, svc := range f.Services {
		if v, ok := svc.Labels[label].(string); ok && v != "" {
			return v
		}
	}
	return ""
}
