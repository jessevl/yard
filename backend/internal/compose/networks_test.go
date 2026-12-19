// @file networks_test.go
// @description AddNetwork, RemoveNetwork, HasNetwork and DeclaresNetwork on the shapes the suite's compose files take: no networks, a list, a map, an existing top-level block.
package compose

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const plainApp = `services:
  app:
    image: x:1
    environment:
      A: ${A}
    labels:
      yard.name: App
`

const listApp = `services:
  app:
    image: x:1
    networks:
      - yard-media
    labels:
      yard.name: App
networks:
  yard-media:
    external: true
`

func TestAddNetworkWithoutList(t *testing.T) {
	out, err := AddNetwork(plainApp, "app", "yard-compass")
	if err != nil {
		t.Fatal(err)
	}
	want := plainApp + "    networks:\n      - default\n      - yard-compass\nnetworks:\n  yard-compass:\n    external: true\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	if !HasNetwork(out, "app", "yard-compass") || HasNetwork(plainApp, "app", "yard-compass") {
		t.Fatal("HasNetwork")
	}
	again, err := AddNetwork(out, "app", "yard-compass")
	if err != nil || again != out {
		t.Fatalf("not idempotent: %v\n%s", err, again)
	}
	back, err := RemoveNetwork(out, "app", "yard-compass")
	if err != nil || back != plainApp {
		t.Fatalf("remove: %v\n%q", err, back)
	}
	if a := Analyze(context.Background(), out, Options{Slug: "app"}); !a.Valid {
		t.Fatalf("not valid: %+v", a.Errors)
	}
}

func TestAddNetworkToList(t *testing.T) {
	out, err := AddNetwork(listApp, "app", "yard-compass")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "      - yard-media\n      - yard-compass\n    labels:") || !strings.HasSuffix(out, "  yard-media:\n    external: true\n  yard-compass:\n    external: true\n") {
		t.Fatalf("got\n%s", out)
	}
	back, err := RemoveNetwork(out, "app", "yard-compass")
	if err != nil || back != listApp {
		t.Fatalf("remove: %v\n%s", err, back)
	}
}

func TestAddNetworkToMap(t *testing.T) {
	in := strings.Replace(listApp, "      - yard-media\n", "      yard-media:\n        aliases: [m]\n", 1)
	out, err := AddNetwork(in, "app", "yard-compass")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "        aliases: [m]\n      yard-compass: {}\n") {
		t.Fatalf("got\n%s", out)
	}
	back, err := RemoveNetwork(out, "app", "yard-compass")
	if err != nil || back != in {
		t.Fatalf("remove: %v\n%s", err, back)
	}
}

func TestNetworkRefusesFlowStyle(t *testing.T) {
	in := strings.Replace(listApp, "    networks:\n      - yard-media\n", "    networks: [yard-media]\n", 1)
	if _, err := AddNetwork(in, "app", "yard-compass"); err == nil {
		t.Fatal("flow style edited")
	}
	if _, err := AddNetwork(plainApp, "nope", "yard-compass"); err == nil {
		t.Fatal("missing service accepted")
	}
	if _, err := AddNetwork(plainApp, "app", "bad name"); err == nil {
		t.Fatal("bad name accepted")
	}
	// Removing from a file that never had it changes nothing.
	if out, err := RemoveNetwork(plainApp, "app", "yard-compass"); err != nil || out != plainApp {
		t.Fatalf("%v %s", err, out)
	}
}

func TestNetworkRefusesNetworkMode(t *testing.T) {
	in := strings.Replace(plainApp, "    image: x:1\n", "    image: x:1\n    network_mode: host\n", 1)
	if _, err := AddNetwork(in, "app", "yard-compass-app"); !errors.Is(err, ErrNetworkMode) {
		t.Fatalf("network_mode: %v", err)
	}
	out, err := AddNetwork(plainApp, "app", "yard-compass-app")
	if err != nil || !DeclaresNetwork(out, "yard-compass-app") || DeclaresNetwork(plainApp, "yard-compass-app") || DeclaresNetwork(out, "yard-compass") {
		t.Fatalf("DeclaresNetwork: %v\n%s", err, out)
	}
}
