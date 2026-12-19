// @file activity.go
// @description The activity feed: Record saves what happened on the box, merges quick repeats, and sends each entry live to admins on the activity topic.
// Used by: internal/apps (container events), and later backups, updates and host care.
//
// The feed is for people, not an audit trail (that is internal/audit): a crash loop must read as one line with a
// count, not forty lines that push everything else off Overview's Activity card.
package activity

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/auth"
)

// Collection holds the feed (migration 005).
const Collection = "events"

// Topic is the realtime topic every new or merged entry is sent on.
const Topic = "activity"

// Window is how long after an entry's first occurrence a repeat with the same key merges into it.
const Window = 5 * time.Minute

// Level is how much an entry needs a person: info (nothing to do), watch (keep an eye on it), failed (act on it).
type Level string

const (
	Info   Level = "info"
	Watch  Level = "watch"
	Failed Level = "failed"
)

// Event is one thing that happened.
type Event struct {
	Kind   string // dotted name: "container.restart"
	Level  Level
	Title  string // one line for the feed
	Detail string // optional, longer
	Link   string // where the entry leads in the UI: "/apps/paperless"
	Actor  string // "user:<id>", "system"
	// Key marks repeats: an event whose key matches an entry first recorded less than Window ago bumps that entry's
	// count (and takes over its title, level and detail) instead of adding a line. Empty never merges.
	Key string
}

// View is an entry as the API and the activity topic send it. Created is the first occurrence, Updated the last.
type View struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	Updated string `json:"updated"`
	Kind    string `json:"kind"`
	Level   string `json:"level"`
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Link    string `json:"link"`
	Actor   string `json:"actor"`
	Count   int    `json:"count"`
}

func viewOf(rec *core.Record) View {
	return View{
		ID:      rec.Id,
		Created: rec.GetString("created"),
		Updated: rec.GetString("updated"),
		Kind:    rec.GetString("kind"),
		Level:   rec.GetString("level"),
		Title:   rec.GetString("title"),
		Detail:  rec.GetString("detail"),
		Link:    rec.GetString("link"),
		Actor:   rec.GetString("actor"),
		Count:   max(rec.GetInt("count"), 1),
	}
}

// mu makes the look-up-then-save of a merge atomic within the process, so two quick repeats can't both add a line.
var mu sync.Mutex

// Record saves e (or merges it into a recent repeat) and broadcasts the entry on Topic.
func Record(app core.App, e Event) (View, error) {
	if e.Level == "" {
		e.Level = Info
	}
	mu.Lock()
	defer mu.Unlock()
	rec, err := recentRepeat(app, e.Key)
	if err != nil {
		return View{}, err
	}
	if rec == nil {
		col, err := app.FindCachedCollectionByNameOrId(Collection)
		if err != nil {
			return View{}, fmt.Errorf("activity: %w", err)
		}
		rec = core.NewRecord(col)
		rec.Set("kind", e.Kind)
		rec.Set("key", e.Key)
		rec.Set("count", 1)
	} else {
		rec.Set("count", rec.GetInt("count")+1)
	}
	rec.Set("level", string(e.Level))
	rec.Set("title", truncate(e.Title, 300))
	rec.Set("detail", truncate(e.Detail, 2000))
	rec.Set("link", e.Link)
	rec.Set("actor", e.Actor)
	if err := app.Save(rec); err != nil {
		return View{}, fmt.Errorf("record activity %s: %w", e.Kind, err)
	}
	v := viewOf(rec)
	Broadcast(app, Topic, v)
	return v, nil
}

// recentRepeat finds the entry a keyed event merges into, or nil.
func recentRepeat(app core.App, key string) (*core.Record, error) {
	if key == "" {
		return nil, nil
	}
	since := types.NowDateTime().Add(-Window).String()
	rec := &core.Record{}
	err := app.RecordQuery(Collection).
		AndWhere(dbx.HashExp{"key": key}).
		AndWhere(dbx.NewExp("created >= {:since}", dbx.Params{"since": since})).
		OrderBy("created DESC").Limit(1).One(rec)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find repeat of %s: %w", key, err)
	}
	return rec, nil
}

// Broadcast sends v as JSON to the admins subscribed to topic. Custom topics carry no access rules of their own:
// anyone can subscribe to any name, so the admin check happens here, per client.
func Broadcast(app core.App, topic string, v any) {
	var clients []subscriptions.Client
	for _, c := range app.SubscriptionsBroker().Clients() {
		if c.HasSubscription(topic) && isAdmin(c) {
			clients = append(clients, c)
		}
	}
	if len(clients) == 0 {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		app.Logger().Error("broadcast", "topic", topic, "error", err)
		return
	}
	msg := subscriptions.Message{Name: topic, Data: data}
	for _, c := range clients {
		routine.FireAndForget(func() { c.Send(msg) })
	}
}

// Subscribed reports whether any admin listens on topic, so callers can skip building a message nobody receives.
func Subscribed(app core.App, topic string) bool {
	for _, c := range app.SubscriptionsBroker().Clients() {
		if c.HasSubscription(topic) && isAdmin(c) {
			return true
		}
	}
	return false
}

func isAdmin(c subscriptions.Client) bool {
	rec, _ := c.Get(apis.RealtimeClientAuthKey).(*core.Record)
	return rec != nil && rec.Collection().Name == "users" && rec.GetString("role") == auth.RoleAdmin
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Cut on a rune boundary so the stored text stays valid UTF-8.
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
