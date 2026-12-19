// @file exec_test.go
// @description Tests for database detection and the dump and import commands: exact argv and exec environment, no shell, secrets only in the exec environment.
package backups

import (
	"context"

	"os"
	"path/filepath"
	"reflect"
	"strings"

	"testing"

	"yard/internal/docker"
)

func TestImageKindAndLabelOverrides(t *testing.T) {
	for image, want := range map[string]string{
		"postgres:16": DBPostgres, "ghcr.io/immich-app/postgres:16-vectorchord": DBPostgres, "tensorchord/pgvecto-rs:pg16": DBPostgres,
		"mariadb:11": DBMariaDB, "docker.io/library/mysql:8": DBMySQL, "redis:7": "", "ghcr.io/foo/postgres-exporter@sha256:abc": DBPostgres, "nginx": "",
	} {
		if got := imageKind(image); got != want {
			t.Errorf("imageKind(%q) = %q, want %q", image, got, want)
		}
	}
	mk := func(image string, labels map[string]string) docker.ContainerDetails {
		d := docker.ContainerDetails{Name: "/app-x-1"}
		d.Config.Image, d.Config.Labels = image, labels
		return d
	}
	cs := []docker.ContainerDetails{
		mk("redis:7", map[string]string{LabelDB: "postgres", docker.LabelService: "cache"}),
		mk("postgres:16", map[string]string{LabelDB: "none"}),
		mk("custom/app:1", map[string]string{LabelDBOld: "mariadb", docker.LabelService: "db"}),
		mk("postgres:16", map[string]string{docker.LabelService: "pg"}),
	}
	got := detect(cs, func(d docker.ContainerDetails) map[string]string { return d.Config.Labels })
	if len(got) != 3 || got[0].Kind != DBPostgres || got[0].Service != "cache" || got[1].Kind != DBMariaDB || got[2].Service != "pg" {
		t.Errorf("detect = %+v", got)
	}
}

func TestDumpWritesToStagingAndRefusesBadDumps(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.root, "stage")
	db := DBSpec{Service: "database", Container: "immich-database", Kind: DBPostgres}
	n, err := h.svc.Dump(context.Background(), db, dir)
	if err != nil || n != int64(len(pgDump)) {
		t.Fatalf("%d %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "database.postgres.dump")); string(b) != pgDump {
		t.Errorf("dump file %q", b)
	}
	// A cut-off dump (no footer) and a failing command both leave nothing behind.
	h.ex.dump = "-- PostgreSQL database cluster dump\nCREATE"
	_ = os.RemoveAll(dir)
	if _, err := h.svc.Dump(context.Background(), db, dir); err == nil {
		t.Error("a dump without its footer was accepted")
	}
	h.ex.exit = 2
	if _, err := h.svc.Dump(context.Background(), db, dir); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("exit code: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*")); len(m) != 0 {
		t.Errorf("files left: %v", m)
	}
}

func hasNoShell(t *testing.T, o ExecOptions) {
	t.Helper()
	for _, a := range o.Cmd {
		if a == "sh" || a == "-c" || a == "bash" {
			t.Errorf("a shell in the argv: %v", o.Cmd)
		}
	}
}

func TestDumpAndImportCommandsAreArgvWithSecretsOnlyInTheExecEnvironment(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.ex.env = map[string]map[string]string{
		"pg":    {"POSTGRES_USER": "immich", "POSTGRES_PASSWORD": "pgsecret"},
		"maria": {"MARIADB_ROOT_PASSWORD": "rootsecret"},
		"my":    {"MYSQL_USER": "nc", "MYSQL_PASSWORD": "usersecret", "MYSQL_DATABASE": "nextcloud"},
		"plain": {},
	}
	type want struct {
		cont string
		kind string
		dump []string
		imp  []string
		env  []string
	}
	for _, w := range []want{
		{"pg", DBPostgres, []string{"pg_dumpall", "--clean", "--if-exists", "-U", "immich"}, []string{"psql", "-U", "immich", "-d", "postgres", "-q"}, []string{"PGPASSWORD=pgsecret"}},
		{"plain", DBPostgres, []string{"pg_dumpall", "--clean", "--if-exists", "-U", "postgres"}, []string{"psql", "-U", "postgres", "-d", "postgres", "-q"}, nil},
		{"maria", DBMariaDB, []string{"mariadb-dump", "-u", "root", "--single-transaction", "--routines", "--events", "--triggers", "--no-tablespaces", "--all-databases"},
			[]string{"mariadb", "-u", "root"}, []string{"MYSQL_PWD=rootsecret"}},
		{"my", DBMySQL, []string{"mysqldump", "-u", "nc", "--single-transaction", "--routines", "--events", "--triggers", "--no-tablespaces", "--databases", "nextcloud"},
			[]string{"mysql", "-u", "nc"}, []string{"MYSQL_PWD=usersecret"}},
	} {
		d := DBSpec{Container: w.cont, Kind: w.kind}
		o, secret, err := h.svc.dumpCmd(ctx, d)
		if err != nil || !reflect.DeepEqual(o.Cmd, w.dump) || !reflect.DeepEqual(o.Env, w.env) {
			t.Errorf("%s dump: %+v %v", w.cont, o, err)
		}
		hasNoShell(t, o)
		for _, a := range o.Cmd {
			if secret != "" && strings.Contains(a, secret) {
				t.Errorf("%s: the secret is in the argv: %v", w.cont, o.Cmd)
			}
		}
		o, _, err = h.svc.importCmd(ctx, d)
		if err != nil || !reflect.DeepEqual(o.Cmd, w.imp) || !reflect.DeepEqual(o.Env, w.env) {
			t.Errorf("%s import: %+v %v", w.cont, o, err)
		}
		hasNoShell(t, o)
	}
	// A failing tool's message never carries the password.
	if got := scrub("FATAL: password pgsecret rejected", "pgsecret"); strings.Contains(got, "pgsecret") {
		t.Errorf("scrub: %q", got)
	}
}

func TestPasswordFilesAreReadWithCatNotAShell(t *testing.T) {
	h := newHarness(t)
	h.ex.env = map[string]map[string]string{"maria": {"MARIADB_ROOT_PASSWORD_FILE": "/run/secrets/root"}}
	h.ex.dump = "filesecret\n"
	o, _, err := h.svc.dumpCmd(context.Background(), DBSpec{Container: "maria", Kind: DBMariaDB})
	if err != nil || !reflect.DeepEqual(o.Env, []string{"MYSQL_PWD=filesecret"}) {
		t.Fatalf("%+v %v", o, err)
	}
	if len(h.ex.calls) != 1 || !reflect.DeepEqual(h.ex.calls[0].Opts.Cmd, []string{"cat", "/run/secrets/root"}) {
		t.Errorf("calls %+v", h.ex.calls)
	}
}
