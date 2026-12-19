// @file auditlog.go
// @description GET /api/yard/audit: the audit log for admins, a page at a time, with each user actor's display name.
// Used by: internal/auth (Routes).
//
// It lives here rather than in internal/audit because internal/auth already imports audit to write entries, and the
// handler needs RequireAdmin; the query itself is audit.List.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

const (
	auditDefaultLimit = 50
	auditMaxLimit     = 200
)

type auditJSON struct {
	ID     string          `json:"id"`
	Time   time.Time       `json:"created"`
	Actor  string          `json:"actor"`
	Name   *string         `json:"actorName"`
	Action string          `json:"action"`
	Target string          `json:"target"`
	IP     string          `json:"ip"`
	Detail json.RawMessage `json:"detail"`
}

func (s *Service) listAudit(e *core.RequestEvent) error {
	if err := RequireAdmin(e); err != nil {
		return err
	}
	q := e.Request.URL.Query()
	limit := auditDefaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > auditMaxLimit {
			return e.BadRequestError("limit must be a number from 1 to 200.", nil)
		}
		limit = n
	}
	page, err := audit.List(s.app, audit.Query{Limit: limit, Before: q.Get("before"), Actor: q.Get("actor"), Action: q.Get("action"), Area: q.Get("area"), Target: q.Get("target")})
	if errors.Is(err, audit.ErrUnknownCursor) {
		return e.BadRequestError("before must be the id of an audit entry.", nil)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	names, err := s.actorNames(page.Items)
	if err != nil {
		return e.InternalServerError("", err)
	}
	items := make([]auditJSON, 0, len(page.Items))
	for _, r := range page.Items {
		item := auditJSON{
			ID:     r.Id,
			Time:   r.GetDateTime("created").Time(),
			Actor:  r.GetString("actor"),
			Action: r.GetString("action"),
			Target: r.GetString("target"),
			IP:     r.GetString("ip"),
			Detail: json.RawMessage("null"),
		}
		if name, ok := names[item.Actor]; ok {
			item.Name = &name
		}
		if raw := r.GetString("detail"); raw != "" {
			item.Detail = json.RawMessage(raw)
		}
		items = append(items, item)
	}
	var next *string
	if page.Next != "" {
		next = &page.Next
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items, "next": next})
}

// actorNames maps each "user:<id>" actor on the page to the person's display name. A removed person has no name,
// and the entry keeps showing the raw actor.
func (s *Service) actorNames(recs []*core.Record) (map[string]string, error) {
	seen := map[string]bool{}
	var ids []string
	for _, r := range recs {
		if id, ok := strings.CutPrefix(r.GetString("actor"), "user:"); ok && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	names := map[string]string{}
	if len(ids) == 0 {
		return names, nil
	}
	users, err := s.app.FindRecordsByIds("users", ids)
	if err != nil {
		return nil, fmt.Errorf("resolve audit actors: %w", err)
	}
	for _, u := range users {
		name := u.GetString("name")
		if name == "" {
			name = u.GetString("linuxName")
		}
		names[audit.UserActor(u)] = name
	}
	return names, nil
}
