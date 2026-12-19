package server

import "testing"

func TestFakeSuitePorts(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := fakeSuitePorts(env(map[string]string{"YARD_SUITE_PORTS": "drift=8091"})); got != nil {
		t.Fatalf("a real host must ignore the override, got %v", got)
	}
	got := fakeSuitePorts(env(map[string]string{"YARD_HOST": "fake", "YARD_SUITE_PORTS": "drift=8091, bad=x,harbour=0"}))
	if len(got) != 1 || got["drift"] != 8091 {
		t.Fatalf("got %v", got)
	}
}
