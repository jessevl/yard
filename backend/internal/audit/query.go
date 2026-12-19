// @file query.go
// @description Reads the audit log a page at a time, newest first, filtered by actor, action, area (action prefix) or target text.
// Used by: internal/auth (GET /api/yard/audit).
//
// Paging uses a cursor, not an offset: new entries arrive all the time, and an offset would shift under the reader.
// The cursor is the id of the last entry on the previous page; entries are ordered by (created, id), both descending,
// so entries written in the same millisecond still page without gaps or repeats.
package audit

import (
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ErrUnknownCursor means Query.Before names no audit entry.
var ErrUnknownCursor = errors.New("unknown audit cursor")

// Query selects a page of the audit log.
type Query struct {
	Limit  int    // entries per page, at least 1
	Before string // the id of the last entry of the previous page; "" for the newest
	Actor  string // exact match, e.g. "user:<id>" or "setup"; "" for all
	Action string // exact match, e.g. "auth.login"; "" for all
	Area   string // the part of the action before its first dot, e.g. "disks" for "disks.setup"; "" for all
	Target string // case-insensitive substring of the target; "" for all
}

// Page is one page of entries, newest first. Next is the cursor for the following page, "" on the last one.
type Page struct {
	Items []*core.Record
	Next  string
}

// List returns one page of the audit log.
func List(app core.App, q Query) (Page, error) {
	if q.Limit < 1 {
		return Page{}, fmt.Errorf("audit list: limit %d", q.Limit)
	}
	query := app.RecordQuery("audit")
	if q.Actor != "" {
		query.AndWhere(dbx.HashExp{"actor": q.Actor})
	}
	if q.Action != "" {
		query.AndWhere(dbx.HashExp{"action": q.Action})
	}
	if q.Area != "" {
		// substr and instr, not LIKE: SQLite has no default escape character, so a target holding % or _ would be a wildcard.
		query.AndWhere(dbx.NewExp("substr([[action]], 1, {:areaLen}) = {:area}", dbx.Params{"areaLen": len(q.Area) + 1, "area": q.Area + "."}))
	}
	if q.Target != "" {
		query.AndWhere(dbx.NewExp("instr(lower([[target]]), lower({:target})) > 0", dbx.Params{"target": q.Target}))
	}
	if q.Before != "" {
		cursor, err := app.FindRecordById("audit", q.Before)
		if err != nil {
			return Page{}, fmt.Errorf("audit cursor %q: %w", q.Before, ErrUnknownCursor)
		}
		// created is stored as text in one fixed format, so text comparison orders it correctly.
		created := cursor.GetDateTime("created").String()
		query.AndWhere(dbx.Or(
			dbx.NewExp("[[created]] < {:cursorCreated}", dbx.Params{"cursorCreated": created}),
			dbx.And(
				dbx.NewExp("[[created]] = {:cursorCreatedEq}", dbx.Params{"cursorCreatedEq": created}),
				dbx.NewExp("[[id]] < {:cursorId}", dbx.Params{"cursorId": cursor.Id}),
			),
		))
	}
	// One extra row tells whether another page follows.
	var recs []*core.Record
	if err := query.OrderBy("created DESC", "id DESC").Limit(int64(q.Limit + 1)).All(&recs); err != nil {
		return Page{}, fmt.Errorf("audit list: %w", err)
	}
	page := Page{Items: recs}
	if len(recs) > q.Limit {
		page.Items = recs[:q.Limit]
		page.Next = page.Items[q.Limit-1].Id
	}
	return page, nil
}
