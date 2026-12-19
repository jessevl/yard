// @file history_test.go
// @description A destination's stored size is recorded after a run and read back through the history endpoint; an unknown destination and a bad range are refused.
package backups

import (
	"net/http"
	"testing"
)

func TestDestinationSizeHistoryIsRecordedAfterARun(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	tok := h.admin()
	url := "/api/yard/backups/destinations/" + dest + "/history"

	var empty struct {
		Range  string       `json:"range"`
		Points [][2]float64 `json:"points"`
	}
	rec := h.call("GET", url, tok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body)
	}
	decode(t, rec.Body.Bytes(), &empty)
	if empty.Range != "30d" || empty.Points == nil || len(empty.Points) != 0 {
		t.Fatalf("before any run: %+v", empty)
	}

	j, err := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/d"}}})
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.wait(job)
	h.idle()

	var got struct {
		Points [][2]float64 `json:"points"`
	}
	decode(t, h.call("GET", url+"?range=1y", tok, "").Body.Bytes(), &got)
	if len(got.Points) != 1 || got.Points[0][1] <= 0 {
		t.Fatalf("after a run: %+v", got.Points)
	}

	if c := h.call("GET", "/api/yard/backups/destinations/nope/history", tok, "").Code; c != http.StatusNotFound {
		t.Errorf("unknown destination: %d", c)
	}
	if c := h.call("GET", url+"?range=5y", tok, "").Code; c != http.StatusBadRequest {
		t.Errorf("bad range: %d", c)
	}
}
