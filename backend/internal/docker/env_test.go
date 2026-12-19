// @file env_test.go
// @description Tests that container environments lose their secrets while decoding.
package docker

import (
	"encoding/json"
	"testing"
)

func TestMaskEnv(t *testing.T) {
	var cfg ContainerConfig
	in := `{"Env":["TZ=Europe/Amsterdam","PAPERLESS_SECRET_KEY=s1","api_key=s2","GITHUB_TOKEN=s3","DB_PASS=s4",
		"POSTGRES_PASSWORD=s5","DATABASE_URL=postgres://paperless:s6@db:5432/paperless","HOME_URL=https://example.net/a@b","EMPTY","X=a=b"]}`
	if err := json.Unmarshal([]byte(in), &cfg); err != nil {
		t.Fatal(err)
	}
	want := Env{
		{Name: "TZ", Value: "Europe/Amsterdam"},
		{Name: "PAPERLESS_SECRET_KEY", Masked: true},
		{Name: "api_key", Masked: true},
		{Name: "GITHUB_TOKEN", Masked: true},
		{Name: "DB_PASS", Masked: true},
		{Name: "POSTGRES_PASSWORD", Masked: true},
		{Name: "DATABASE_URL", Value: "postgres://paperless:xxxxx@db:5432/paperless", Masked: true},
		{Name: "HOME_URL", Value: "https://example.net/a@b"},
		{Name: "EMPTY"},
		{Name: "X", Value: "a=b"},
	}
	if len(cfg.Env) != len(want) {
		t.Fatalf("env = %+v", cfg.Env)
	}
	for i := range want {
		if cfg.Env[i] != want[i] {
			t.Errorf("env[%d] = %+v, want %+v", i, cfg.Env[i], want[i])
		}
	}
}

func TestEnvRoundTripStaysMasked(t *testing.T) {
	var e Env
	in := `[{"name":"TZ","value":"UTC"},{"name":"API_TOKEN","value":"sneaked-in"},{"name":"X","value":"","masked":true}]`
	if err := json.Unmarshal([]byte(in), &e); err != nil {
		t.Fatal(err)
	}
	want := Env{{Name: "TZ", Value: "UTC"}, {Name: "API_TOKEN", Masked: true}, {Name: "X", Masked: true}}
	for i := range want {
		if e[i] != want[i] {
			t.Errorf("env[%d] = %+v, want %+v", i, e[i], want[i])
		}
	}
}
