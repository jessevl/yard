// @file api.go
// @description GET /api/yard/activity (docs/api/activity.md): the feed, newest first, paged by a created-time cursor.
package activity

import (
	"fmt"
	"net/http"
	"strconv"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/auth"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// Page is one page of the feed. Next is the cursor for the following (older) page, or "" at the end.
type Page struct {
	Items []View `json:"items"`
	Next  string `json:"next"`
}

// Routes registers the activity endpoint.
func Routes(app core.App, rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/activity", func(e *core.RequestEvent) error { return list(app, e) })
}

func list(app core.App, e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	q := e.Request.URL.Query()
	limit := defaultLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return e.BadRequestError(fmt.Sprintf("limit must be a number from 1 to %d.", maxLimit), nil)
		}
		limit = n
	}
	// One more than asked tells whether another page follows without a count query.
	query := app.RecordQuery(Collection).OrderBy("created DESC", "rowid DESC").Limit(int64(limit + 1))
	if s := q.Get("before"); s != "" {
		before, err := types.ParseDateTime(s)
		if err != nil || before.IsZero() {
			return e.BadRequestError("before must be the created time of an entry.", nil)
		}
		query = query.AndWhere(dbx.NewExp("created < {:before}", dbx.Params{"before": before.String()}))
	}
	var recs []*core.Record
	if err := query.All(&recs); err != nil {
		return e.InternalServerError("Could not read the activity feed.", fmt.Errorf("list activity: %w", err))
	}
	page := Page{Items: make([]View, 0, min(len(recs), limit))}
	for i, rec := range recs {
		if i == limit {
			page.Next = page.Items[limit-1].Created
			break
		}
		page.Items = append(page.Items, viewOf(rec))
	}
	return e.JSON(http.StatusOK, page)
}
