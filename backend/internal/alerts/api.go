// @file api.go
// @description The alerts endpoints: list, the attention strip, acknowledge, and the rules; plus the admin-only realtime topic "alerts".
package alerts

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Topic is the realtime topic alert changes are sent on.
const Topic = "alerts"

const (
	defaultLimit = 50
	maxLimit     = 200
)

// Routes registers the alerts endpoints.
func (e *Engine) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/alerts", e.list)
	rt.GET("/api/yard/attention", e.attention)
	rt.POST("/api/yard/alerts/{id}/ack", e.ack)
	rt.GET("/api/yard/alert-rules", e.getRules)
	rt.PUT("/api/yard/alert-rules", e.putRules)
}

func toAlerts(recs []*core.Record) []Alert {
	out := make([]Alert, 0, len(recs))
	for _, r := range recs {
		out = append(out, alertOf(r))
	}
	return out
}

func (e *Engine) list(re *core.RequestEvent) error {
	if err := auth.RequireAdmin(re); err != nil {
		return err
	}
	q := re.Request.URL.Query()
	limit := defaultLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return re.BadRequestError(fmt.Sprintf("limit must be a number from 1 to %d.", maxLimit), nil)
		}
		limit = n
	}
	query := e.app.RecordQuery(Collection).OrderBy("opened DESC", "rowid DESC").Limit(int64(limit))
	switch q.Get("state") {
	case "", "open":
		query = query.AndWhere(dbx.HashExp{"resolved": ""})
	case "resolved":
		query = query.AndWhere(dbx.Not(dbx.HashExp{"resolved": ""}))
	case "all":
	default:
		return re.BadRequestError("state must be open, resolved or all.", nil)
	}
	var recs []*core.Record
	if err := query.All(&recs); err != nil {
		return re.InternalServerError("Could not read alerts.", fmt.Errorf("list alerts: %w", err))
	}
	return re.JSON(http.StatusOK, toAlerts(recs))
}

// attention is the strip on Overview: open alerts nobody has acknowledged, failed first, then newest.
func (e *Engine) attention(re *core.RequestEvent) error {
	if err := auth.RequireAdmin(re); err != nil {
		return err
	}
	var recs []*core.Record
	err := e.app.RecordQuery(Collection).AndWhere(dbx.HashExp{"resolved": "", "acked": ""}).OrderBy("opened DESC", "rowid DESC").All(&recs)
	if err != nil {
		return re.InternalServerError("Could not read alerts.", fmt.Errorf("attention: %w", err))
	}
	out := toAlerts(recs)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Level == LevelFailed && out[j].Level != LevelFailed })
	return re.JSON(http.StatusOK, out)
}

func (e *Engine) ack(re *core.RequestEvent) error {
	if err := auth.RequireAdmin(re); err != nil {
		return err
	}
	rec, err := e.app.FindRecordById(Collection, re.Request.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return re.NotFoundError("There is no such alert.", nil)
	}
	if err != nil {
		return re.InternalServerError("Could not read the alert.", fmt.Errorf("find alert: %w", err))
	}
	if !rec.GetDateTime("resolved").IsZero() {
		return re.Error(http.StatusConflict, "This alert has already resolved.", nil)
	}
	if rec.GetDateTime("acked").IsZero() {
		actor := audit.UserActor(re.Auth)
		rec.Set("acked", e.now())
		rec.Set("ackedBy", actor)
		if err := e.app.Save(rec); err != nil {
			return re.InternalServerError("Could not acknowledge the alert.", fmt.Errorf("ack alert: %w", err))
		}
		if err := audit.Log(e.app, audit.Entry{Actor: actor, Action: "alerts.ack", Target: "alert:" + rec.Id, IP: re.RealIP(),
			Detail: map[string]any{"key": rec.GetString("key"), "title": rec.GetString("title")}}); err != nil {
			return re.InternalServerError("Acknowledged, but the change could not be audited.", err)
		}
		e.broadcast("acked", alertOf(rec))
	}
	return re.JSON(http.StatusOK, alertOf(rec))
}

func (e *Engine) rules() ([]Rule, error) {
	byKey, err := loadRules(e.app)
	if err != nil {
		return nil, err
	}
	out := make([]Rule, 0, len(byKey))
	for _, k := range ruleOrder {
		if r, ok := byKey[k]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (e *Engine) getRules(re *core.RequestEvent) error {
	if err := auth.RequireAdmin(re); err != nil {
		return err
	}
	rules, err := e.rules()
	if err != nil {
		return re.InternalServerError("Could not read the alert rules.", err)
	}
	return re.JSON(http.StatusOK, rules)
}

// putRules edits some or all rules; every edit is checked before any is saved.
func (e *Engine) putRules(re *core.RequestEvent) error {
	if err := auth.RequireAdmin(re); err != nil {
		return err
	}
	var edits []RuleEdit
	dec := json.NewDecoder(http.MaxBytesReader(re.Response, re.Request.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&edits); err != nil {
		return re.BadRequestError("The rules could not be read.", err)
	}
	current, err := loadRules(e.app)
	if err != nil {
		return re.InternalServerError("Could not read the alert rules.", err)
	}
	var changed []Rule
	for _, ed := range edits {
		r, ok := current[ed.Key]
		if !ok {
			return re.BadRequestError(fmt.Sprintf("There is no rule %q.", ed.Key), nil)
		}
		next, msg := ed.apply(r)
		if msg != "" {
			return re.BadRequestError(msg, nil)
		}
		current[ed.Key] = next
		changed = append(changed, next)
	}
	err = e.app.RunInTransaction(func(tx core.App) error {
		for _, r := range changed {
			if err := saveRule(tx, r); err != nil {
				return err
			}
		}
		return audit.Log(tx, audit.Entry{Actor: audit.UserActor(re.Auth), Action: "alerts.rules", Target: "alert_rules", IP: re.RealIP(),
			Detail: map[string]any{"rules": changed}})
	})
	if err != nil {
		return re.InternalServerError("Could not save the alert rules.", err)
	}
	e.Poke()
	rules, err := e.rules()
	if err != nil {
		return re.InternalServerError("Could not read the alert rules.", err)
	}
	return re.JSON(http.StatusOK, rules)
}

// broadcast sends a change to admins subscribed to Topic. Custom topics carry no access rules of their own, so the
// check happens here: anyone can subscribe to the name, but only admins receive.
func (e *Engine) broadcast(action string, a Alert) {
	data, err := json.Marshal(map[string]any{"action": action, "alert": a})
	if err != nil {
		return
	}
	msg := subscriptions.Message{Name: Topic, Data: data}
	for _, client := range e.app.SubscriptionsBroker().Clients() {
		if !client.HasSubscription(Topic) || !isAdmin(client) {
			continue
		}
		routine.FireAndForget(func() { client.Send(msg) })
	}
}

func isAdmin(client subscriptions.Client) bool {
	rec, _ := client.Get(apis.RealtimeClientAuthKey).(*core.Record)
	return rec != nil && rec.Collection().Name == "users" && rec.GetString("role") == auth.RoleAdmin
}
