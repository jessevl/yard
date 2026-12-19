// @file media_http.go
// @description The small HTTP client every media recipe talks through: JSON or form bodies, headers per call, answers decoded into any, and errors that say what the app said in a sentence with every secret value masked. Nothing here logs a request.
// Used by: media_*.go recipes.
package catalogue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxAnswer bounds what a recipe reads from an app.
const maxAnswer = 8 << 20

// httpError is an answer other than success. Message is the app's own words, trimmed.
type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the app answered %d", e.Status)
	}
	return fmt.Sprintf("the app answered %d: %s", e.Status, e.Message)
}

// sentence is what a person reads for err: the app's own message when it gave one.
func sentence(err error) string {
	var he *httpError
	if errors.As(err, &he) {
		if he.Message != "" {
			return he.Message
		}
		return fmt.Sprintf("The app answered %d.", he.Status)
	}
	return "Yard could not reach the app. " + err.Error()
}

// api is one app's address, its headers and the values to mask in anything it says.
type api struct {
	c       *http.Client
	base    string
	headers map[string]string
	mask    []string
}

func (e MediaEnv) api(id string, headers map[string]string, mask ...string) api {
	return api{c: e.Client, base: strings.TrimRight(e.URL(id), "/"), headers: headers, mask: mask}
}

// reply is a finished call.
type reply struct {
	Status int
	Body   []byte
	Header http.Header
}

// call sends body (a form, a JSON-encodable value, or nil) and returns the answer for any 2xx status; other statuses
// are an *httpError. A transport error is returned without the address: it may carry a key in a query string.
func (a api) call(ctx context.Context, method, path string, body any) (reply, error) {
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case url.Values:
		rd, ctype = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return reply{}, fmt.Errorf("encode the request: %w", err)
		}
		rd, ctype = bytes.NewReader(raw), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return reply{}, errors.New("build the request")
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range a.headers {
		req.Header.Set(k, v)
	}
	res, err := a.c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return reply{}, ctx.Err()
		}
		return reply{}, errors.New("the app did not answer")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	out := reply{Status: res.StatusCode, Body: raw, Header: res.Header}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, &httpError{Status: res.StatusCode, Message: a.message(raw)}
	}
	return out, nil
}

// message pulls the words out of an app's error body: {"message"}, {"errorMessage"}, a list of validation failures, or
// plain text.
func (a api) message(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	var v any
	if json.Unmarshal(raw, &v) == nil {
		text = firstMessage(v)
	}
	for _, m := range a.mask {
		if len(m) >= 4 {
			text = strings.ReplaceAll(text, m, "••••••••")
		}
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

func firstMessage(v any) string {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			if m := firstMessage(e); m != "" {
				return m
			}
		}
	case map[string]any:
		for _, k := range []string{"errorMessage", "message", "error"} {
			if s, ok := t[k].(string); ok && s != "" {
				return s
			}
		}
	case string:
		return t
	}
	return ""
}

// getJSON decodes the answer of a GET into v.
func (a api) getJSON(ctx context.Context, path string, v any) error {
	r, err := a.call(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(r.Body, v); err != nil {
		return errors.New("the app's answer was not what Yard expected")
	}
	return nil
}

// obj and friends read loosely typed JSON: schemas and settings objects carry fields Yard does not know and must send back.
type obj = map[string]any

func str(o obj, k string) string {
	s, _ := o[k].(string)
	return s
}

// joinNames joins host names the way SABnzbd lists them.
func joinNames(sep string, names []string) string { return strings.Join(names, sep) }
