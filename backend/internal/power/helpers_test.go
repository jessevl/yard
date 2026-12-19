// @file helpers_test.go
// @description Small request helpers for the power tests.
package power

import (
	"net/http/httptest"
	"strings"

	"yard/internal/testutil"
)

func doRequest(srv *testutil.Server, method, path, tok, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", tok)
	}
	rec := srv.Do(req)
	return rec.Code, rec.Body.String()
}

func between(s, a, b string) string {
	_, rest, ok := strings.Cut(s, a)
	if !ok {
		return ""
	}
	out, _, _ := strings.Cut(rest, b)
	return out
}
