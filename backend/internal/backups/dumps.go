// @file dumps.go
// @description Database detection and dumps for consistent app backups: Postgres, MySQL, MariaDB and SQLite found by image name or `yard.backup.*` labels, dumped and re-imported through container exec with an argv, never through a shell.
// Used by: plan.go, run.go, restore_app.go.
//
// The commands run inside the database's own container with an argv (no `sh -c`), so credentials come from that
// container's environment: Postgres trusts local socket connections in the official image, MySQL and MariaDB get their
// password through MYSQL_PWD in the exec environment, never in the argument list. A dump is written to the staging
// directory, which the app's snapshot includes.
package backups

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"yard/internal/docker"
)

// Database kinds.
const (
	DBPostgres = "postgres"
	DBMySQL    = "mysql"
	DBMariaDB  = "mariadb"
	DBSQLite   = "sqlite"
)

// Labels an app can set on a service to describe its data. `yard.db` is the older name of `yard.backup.db`.
const (
	LabelDB     = "yard.backup.db"
	LabelDBOld  = "yard.db"
	LabelSQLite = "yard.backup.sqlite" // path of the SQLite file inside the container
	LabelMode   = "yard.backup.mode"   // dump, stop or live for the whole app
	// LabelExclude lists paths inside the container, separated by commas, that the file backup leaves out.
	LabelExclude = "yard.backup.exclude"
)

// DBSpec is one database found in an app.
type DBSpec struct {
	Service   string `json:"service"`
	Container string `json:"container"`
	Kind      string `json:"kind"`
	// DataDirs are the paths inside the container where the engine keeps its files; their volumes are left out of the
	// file backup when a dump is taken, because live database files are not a consistent copy.
	DataDirs []string `json:"-"`
	image    string
	sqlite   string
}

// File is the dump's name in the staging directory.
func (d DBSpec) File() string { return d.Service + "." + d.Kind + ".dump" }

// imageKind guesses the engine from an image reference ("ghcr.io/immich-app/postgres:16", "tensorchord/pgvecto-rs").
func imageKind(image string) string {
	repo := strings.ToLower(image)
	if i := strings.LastIndex(repo, "@"); i >= 0 {
		repo = repo[:i]
	}
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	name := repo[strings.LastIndex(repo, "/")+1:]
	switch {
	case strings.Contains(name, "mariadb"):
		return DBMariaDB
	case strings.Contains(name, "mysql"):
		return DBMySQL
	case strings.Contains(name, "postgres") || strings.Contains(name, "pgvecto") || strings.Contains(name, "pgvector") ||
		strings.Contains(name, "timescale") || strings.Contains(name, "postgis"):
		return DBPostgres
	}
	return ""
}

// detect finds the databases among an app's containers. A label wins over the image name; "none" turns a service off.
func detect(cs []docker.ContainerDetails, labelsOf func(docker.ContainerDetails) map[string]string) []DBSpec {
	var out []DBSpec
	for _, c := range cs {
		l := labelsOf(c)
		kind := strings.ToLower(strings.TrimSpace(firstNonEmpty(l[LabelDB], l[LabelDBOld])))
		if kind == "none" {
			continue
		}
		if kind == "" {
			kind = imageKind(c.Config.Image)
		}
		if kind == "" {
			continue
		}
		spec := DBSpec{Service: l[docker.LabelService], Container: strings.TrimPrefix(c.Name, "/"), Kind: kind, image: c.Config.Image}
		if spec.Service == "" {
			spec.Service = spec.Container
		}
		switch kind {
		case DBPostgres:
			spec.DataDirs = []string{"/var/lib/postgresql/data", "/var/lib/postgresql", "/bitnami/postgresql"}
		case DBMySQL, DBMariaDB:
			spec.DataDirs = []string{"/var/lib/mysql", "/bitnami/mysql", "/bitnami/mariadb"}
		case DBSQLite:
			spec.sqlite = l[LabelSQLite]
		default:
			continue
		}
		out = append(out, spec)
	}
	return out
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// needsStop is true for databases Yard cannot dump from outside, so the app is paused instead.
func (d DBSpec) needsStop() bool { return d.Kind == DBSQLite && d.sqlite == "" }

// Yard never holds an app's secrets (docker.Env drops them while decoding), so the database commands get their
// credentials by asking the engine for the few variables the database image itself defines (EnvValues), and hand them
// to the tool through the exec environment (PGPASSWORD, MYSQL_PWD), never the argument list. The command is a plain
// argv: no shell, nothing spliced into a string. Postgres' official image also trusts its local socket.

// pgEnvNames and mysqlEnvNames are the only variables read from a database container.
var (
	pgEnvNames    = []string{"POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_PASSWORD_FILE"}
	mysqlEnvNames = []string{
		"MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD", "MYSQL_ROOT_PASSWORD_FILE", "MARIADB_ROOT_PASSWORD_FILE",
		"MYSQL_ALLOW_EMPTY_PASSWORD", "MARIADB_ALLOW_EMPTY_ROOT_PASSWORD",
		"MYSQL_USER", "MARIADB_USER", "MYSQL_PASSWORD", "MARIADB_PASSWORD", "MYSQL_PASSWORD_FILE", "MARIADB_PASSWORD_FILE",
		"MYSQL_DATABASE", "MARIADB_DATABASE",
	}
)

// secretFile reads a password file (Docker secrets, *_FILE variables) from inside the container with a plain `cat`.
func (s *Service) secretFile(ctx context.Context, container, path string) string {
	if path == "" {
		return ""
	}
	var out bytes.Buffer
	res, err := s.o.Exec.Exec(ctx, container, ExecOptions{Cmd: []string{"cat", path}, Stdout: &out})
	if err != nil || res.ExitCode != 0 {
		return ""
	}
	return strings.TrimRight(out.String(), "\r\n")
}

// dbAuth is how the tools sign in: user, the database to dump (empty means all), and the exec environment.
type dbAuth struct {
	user string
	db   string
	env  []string
	// secret is the password, kept to scrub it from messages.
	secret string
}

func (s *Service) pgAuth(ctx context.Context, d DBSpec) (dbAuth, error) {
	v, err := s.o.Exec.EnvValues(ctx, d.Container, pgEnvNames...)
	if err != nil {
		return dbAuth{}, fmt.Errorf("read the settings of %s: %w", d.Container, err)
	}
	a := dbAuth{user: firstNonEmpty(v["POSTGRES_USER"], "postgres")}
	a.secret = firstNonEmpty(v["POSTGRES_PASSWORD"], s.secretFile(ctx, d.Container, v["POSTGRES_PASSWORD_FILE"]))
	if a.secret != "" {
		a.env = []string{"PGPASSWORD=" + a.secret}
	}
	return a, nil
}

// mysqlAuth picks root with its password when the image has one, otherwise the app's own user and database.
func (s *Service) mysqlAuth(ctx context.Context, d DBSpec) (dbAuth, error) {
	v, err := s.o.Exec.EnvValues(ctx, d.Container, mysqlEnvNames...)
	if err != nil {
		return dbAuth{}, fmt.Errorf("read the settings of %s: %w", d.Container, err)
	}
	a := dbAuth{user: "root"}
	a.secret = firstNonEmpty(v["MYSQL_ROOT_PASSWORD"], v["MARIADB_ROOT_PASSWORD"],
		s.secretFile(ctx, d.Container, v["MYSQL_ROOT_PASSWORD_FILE"]), s.secretFile(ctx, d.Container, v["MARIADB_ROOT_PASSWORD_FILE"]))
	user := firstNonEmpty(v["MYSQL_USER"], v["MARIADB_USER"])
	if a.secret == "" && v["MYSQL_ALLOW_EMPTY_PASSWORD"] == "" && v["MARIADB_ALLOW_EMPTY_ROOT_PASSWORD"] == "" && user != "" {
		a.user = user
		a.db = firstNonEmpty(v["MYSQL_DATABASE"], v["MARIADB_DATABASE"])
		a.secret = firstNonEmpty(v["MYSQL_PASSWORD"], v["MARIADB_PASSWORD"],
			s.secretFile(ctx, d.Container, v["MYSQL_PASSWORD_FILE"]), s.secretFile(ctx, d.Container, v["MARIADB_PASSWORD_FILE"]))
	}
	if a.secret != "" {
		a.env = []string{"MYSQL_PWD=" + a.secret}
	}
	return a, nil
}

func (s *Service) mysqlDump(ctx context.Context, d DBSpec, bin string) (ExecOptions, dbAuth, error) {
	a, err := s.mysqlAuth(ctx, d)
	if err != nil {
		return ExecOptions{}, a, err
	}
	cmd := []string{bin, "-u", a.user, "--single-transaction", "--routines", "--events", "--triggers", "--no-tablespaces"}
	if a.db != "" {
		cmd = append(cmd, "--databases", a.db)
	} else {
		cmd = append(cmd, "--all-databases")
	}
	return ExecOptions{Cmd: cmd, Env: a.env}, a, nil
}

// dumpCmd returns the exec that writes d's dump to stdout, and the secret to scrub from its messages.
func (s *Service) dumpCmd(ctx context.Context, d DBSpec) (ExecOptions, string, error) {
	switch d.Kind {
	case DBPostgres:
		a, err := s.pgAuth(ctx, d)
		return ExecOptions{Cmd: []string{"pg_dumpall", "--clean", "--if-exists", "-U", a.user}, Env: a.env}, a.secret, err
	case DBMySQL:
		o, a, err := s.mysqlDump(ctx, d, "mysqldump")
		return o, a.secret, err
	case DBMariaDB:
		o, a, err := s.mysqlDump(ctx, d, "mariadb-dump")
		return o, a.secret, err
	case DBSQLite:
		return ExecOptions{Cmd: []string{"sqlite3", d.sqlite, ".dump"}}, "", nil
	}
	return ExecOptions{}, "", fmt.Errorf("no dump for %s", d.Kind)
}

// scrub removes a secret from text that may be shown or logged.
func scrub(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "***")
}

// Dump writes d's dump to dir and returns its size. A dump that fails or is empty is an error, and no partial file stays.
func (s *Service) Dump(ctx context.Context, d DBSpec, dir string) (int64, error) {
	o, secret, err := s.dumpCmd(ctx, d)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, fmt.Errorf("staging directory: %w", err)
	}
	target := filepath.Join(dir, d.File())
	f, err := os.OpenFile(target+".part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("staging file: %w", err)
	}
	cw := &countWriter{w: f}
	o.Stdout = cw
	res, runErr := s.o.Exec.Exec(ctx, d.Container, o)
	closeErr := f.Close()
	fail := func(e error) (int64, error) {
		_ = os.Remove(target + ".part")
		return 0, e
	}
	switch {
	case runErr != nil:
		return fail(fmt.Errorf("dump %s: %w", d.Service, runErr))
	case res.ExitCode != 0:
		return fail(fmt.Errorf("dump %s: %s exited with %d: %s", d.Service, o.Cmd[0], res.ExitCode, truncate(scrub(res.Stderr, secret), 300)))
	case closeErr != nil:
		return fail(fmt.Errorf("dump %s: %w", d.Service, closeErr))
	case cw.n == 0:
		return fail(fmt.Errorf("dump %s: the database gave an empty dump", d.Service))
	}
	if !dumpComplete(d.Kind, target+".part") {
		return fail(fmt.Errorf("dump %s: the dump is cut short; the database may have stopped", d.Service))
	}
	if err := os.Rename(target+".part", target); err != nil {
		return fail(fmt.Errorf("dump %s: %w", d.Service, err))
	}
	return cw.n, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func (s *Service) importCmd(ctx context.Context, d DBSpec) (ExecOptions, string, error) {
	switch d.Kind {
	case DBPostgres:
		a, err := s.pgAuth(ctx, d)
		return ExecOptions{Cmd: []string{"psql", "-U", a.user, "-d", "postgres", "-q"}, Env: a.env}, a.secret, err
	case DBMySQL, DBMariaDB:
		a, err := s.mysqlAuth(ctx, d)
		bin := "mysql"
		if d.Kind == DBMariaDB {
			bin = "mariadb"
		}
		return ExecOptions{Cmd: []string{bin, "-u", a.user}, Env: a.env}, a.secret, err
	case DBSQLite:
		return ExecOptions{}, "", fmt.Errorf("a SQLite file is restored with the app's files")
	}
	return ExecOptions{}, "", fmt.Errorf("no import for %s", d.Kind)
}

// Import reads the dump at file into the database. Postgres dumps made with --clean replace what is there.
func (s *Service) Import(ctx context.Context, d DBSpec, file string) error {
	o, secret, err := s.importCmd(ctx, d)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("open dump: %w", err)
	}
	defer f.Close()
	o.Stdin = f
	res, err := s.o.Exec.Exec(ctx, d.Container, o)
	if err != nil {
		return fmt.Errorf("import %s: %w", d.Service, err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("import %s: %s exited with %d: %s", d.Service, o.Cmd[0], res.ExitCode, truncate(scrub(res.Stderr, secret), 300))
	}
	return nil
}

// dumpComplete checks a Postgres dump ends the way pg_dumpall ends a good one (a cut-off pipe leaves no footer).
func dumpComplete(kind, file string) bool {
	if kind != DBPostgres {
		return true
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return false
	}
	n := min(st.Size(), 512)
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, st.Size()-n); err != nil {
		return false
	}
	return bytes.Contains(buf, []byte("PostgreSQL database cluster dump complete"))
}
