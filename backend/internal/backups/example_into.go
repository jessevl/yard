// @file example_into.go
// @description The example box's stand-in for a suite app that takes files back (`YARD_HOST=fake`): it answers the restore contract (info, plan, blob, apply) in memory so "Back into <app>" can be driven end to end without a real app. It keeps nothing: a file called "Pancakes recipe.txt" is "already there", one called "2025 return.pdf" finds its name taken and comes back as "2025 return (2).pdf", every other file is new.
// Used by: internal/server (fake wiring).
package backups

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"
)

// FakeSuite is the example box's suite: Drift, running and able to take files back.
type FakeSuite struct{}

// Managed knows the example Drift only.
func (FakeSuite) Managed(slug string) (string, bool) { return "Drift", slug == "drift" }

// BundledLabel has nothing to add: the example containers carry their labels.
func (FakeSuite) BundledLabel(string, string) string { return "" }

// Do answers the app's routes the way the contract says.
func (FakeSuite) Do(ctx context.Context, slug, method, target string, body io.Reader, _ int64, _ int64) (int, []byte, error) {
	route := strings.SplitN(target, "?", 2)[0]
	switch {
	case slug != "drift":
		return http.StatusNotFound, nil, nil
	case method == http.MethodGet && route == "/api/suite/info":
		return http.StatusOK, []byte(`{"name":"Drift","restore":1}`), nil
	case method == http.MethodPut && route == "/api/suite/restore/blob":
		_, err := io.Copy(io.Discard, body)
		return http.StatusOK, []byte(`{"ok":true}`), err
	case method == http.MethodPost && (route == "/api/suite/restore/plan" || route == "/api/suite/restore/apply"):
		var in struct {
			Rows []appRow `json:"rows"`
		}
		if err := json.NewDecoder(body).Decode(&in); err != nil {
			return http.StatusBadRequest, []byte(`{"message":"Send JSON."}`), nil
		}
		apply := strings.HasSuffix(route, "/apply")
		rows := make([]map[string]any, len(in.Rows))
		for i, r := range in.Rows {
			rows[i] = exampleAnswer(r, apply)
		}
		out, _ := json.Marshal(map[string]any{"rows": rows})
		return http.StatusOK, out, nil
	}
	return http.StatusNotFound, nil, nil
}

func exampleAnswer(r appRow, apply bool) map[string]any {
	name := path.Base(r.Path)
	switch {
	case r.Kind == IdxNative:
		return map[string]any{"fate": "refused", "result": "refused", "reason": "Pages, task lists, whiteboards, bases and albums come back only with a restore of all of Drift."}
	case name == "Pancakes recipe.txt":
		return map[string]any{"fate": "same", "result": "same", "as": r.Path}
	case name == "2025 return.pdf":
		as := path.Join(path.Dir(r.Path), "2025 return (2).pdf")
		return map[string]any{"fate": "restore", "result": "restored", "as": as, "need": !apply}
	}
	return map[string]any{"fate": "restore", "result": "restored", "as": r.Path, "need": !apply}
}
