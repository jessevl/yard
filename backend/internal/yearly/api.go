// @file api.go
// @description The year endpoint (docs/api/year.md): GET /api/yard/year?year=YYYY, admin only.
// Used by: internal/server.
package yearly

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
)

// Routes registers the endpoint. days reads the hourly metrics for the days-up count.
func Routes(app core.App, days DaysSource, rt *router.Router[*core.RequestEvent]) {
	routes(app, days, time.Now, rt)
}

func routes(app core.App, days DaysSource, now func() time.Time, rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/year", func(e *core.RequestEvent) error {
		if err := auth.RequireAdmin(e); err != nil {
			return err
		}
		t := now().In(time.Local)
		year := t.Year()
		if s := e.Request.URL.Query().Get("year"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < FirstYear || n > t.Year() {
				return e.BadRequestError(fmt.Sprintf("year must be a number from %d to %d.", FirstYear, t.Year()), nil)
			}
			year = n
		}
		out, err := Compute(e.Request.Context(), app, days, year, time.Local)
		if err != nil {
			return e.InternalServerError("Could not count the year.", err)
		}
		return e.JSON(http.StatusOK, out)
	})
}
