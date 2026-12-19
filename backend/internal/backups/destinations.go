// @file destinations.go
// @description Backup destinations: a folder, a USB backup disk, S3-compatible storage, an SFTP server or Azure Blob Storage. Each is one restic repository, tested and initialised on save, with its credentials and password sealed.
// Used by: api.go, run.go, restore.go, check.go, recover.go.
//
// The repository password is derived from the recovery key (secrets.Box.Derive), so a destination can be opened on a
// new box from the recovery key and the connection details alone. A person who points Yard at a repository
// made elsewhere brings its password, which is then stored sealed like the credentials.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// Destination kinds.
const (
	KindLocal = "local"
	KindUSB   = "usb"
	KindS3    = "s3"
	KindSFTP  = "sftp"
	KindAzure = "azure"
)

// ErrDestinationAbsent: the destination's disk is not connected.
var ErrDestinationAbsent = errors.New("the backup disk is not connected")

// DestConfig is the part of a destination that is not secret.
type DestConfig struct {
	// local: Path is a folder on the box. usb: DiskSerial names the disk and Subdir the folder on it.
	Path       string `json:"path,omitempty"`
	DiskSerial string `json:"diskSerial,omitempty"`
	DiskLabel  string `json:"diskLabel,omitempty"`
	Subdir     string `json:"subdir,omitempty"`
	// s3
	Endpoint string `json:"endpoint,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
	Region   string `json:"region,omitempty"`
	Prefix   string `json:"prefix,omitempty"`
	// sftp
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	User       string `json:"user,omitempty"`
	RemotePath string `json:"remotePath,omitempty"`
	// azure: the storage account, the container, an optional folder inside it, the endpoint suffix of another Azure cloud
	// (empty means core.windows.net) and which credential is stored ("key" or "sas"; not secret, it only says which).
	Account        string `json:"account,omitempty"`
	Container      string `json:"container,omitempty"`
	Folder         string `json:"folder,omitempty"`
	EndpointSuffix string `json:"endpointSuffix,omitempty"`
	// CustomEndpoint confirms that EndpointSuffix is not one of Azure's own: the key or SAS token goes to that host.
	CustomEndpoint bool   `json:"customEndpoint,omitempty"`
	Auth           string `json:"auth,omitempty"`
}

// Credentials are the sealed part: S3 keys, an SSH private key, or one of an Azure account key and a SAS token.
type Credentials struct {
	AccessKey  string `json:"accessKey,omitempty"`
	SecretKey  string `json:"secretKey,omitempty"`
	PrivateKey string `json:"privateKey,omitempty"`
	AccountKey string `json:"accountKey,omitempty"`
	SasToken   string `json:"sasToken,omitempty"`
}

// DestinationInput is what a person sends to create or change a destination.
type DestinationInput struct {
	Name   string     `json:"name"`
	Kind   string     `json:"kind"`
	Config DestConfig `json:"config"`
	// Credentials, when empty on an update, keep the stored ones.
	Credentials Credentials `json:"credentials"`
	// RepoPassword is only for connecting an existing repository; empty means Yard's own (derived) password.
	RepoPassword string `json:"repoPassword,omitempty"`
}

// CheckStatus is the last integrity check of a destination.
type CheckStatus struct {
	At     time.Time `json:"at"`
	OK     bool      `json:"ok"`
	Errors int       `json:"errors"`
	Detail string    `json:"detail,omitempty"`
	Subset int       `json:"subset"`
}

// Usage is the size of a repository.
type Usage struct {
	Bytes     int64     `json:"bytes"`
	Snapshots int       `json:"snapshots"`
	At        time.Time `json:"at"`
}

// Destination is a destination as the API shows it. Secrets are never included; HasCredentials says they exist.
type Destination struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Kind           string       `json:"kind"`
	Config         DestConfig   `json:"config"`
	HasCredentials bool         `json:"hasCredentials"`
	OwnPassword    bool         `json:"ownPassword"`
	InitialisedAt  *time.Time   `json:"initialisedAt,omitempty"`
	LastCheck      *CheckStatus `json:"lastCheck,omitempty"`
	Usage          *Usage       `json:"usage,omitempty"`
	// Available is false when a USB destination's disk is not connected. Reason says why, in words.
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Jobs      int    `json:"jobs"`
	Address   string `json:"address"`
	// Gone is true when Yard last found no backups there (deleted outside Yard); Start again makes new ones.
	Gone bool `json:"gone"`
}

func (s *Service) destView(ctx context.Context, rec *core.Record) Destination {
	d := Destination{ID: rec.Id, Name: rec.GetString("name"), Kind: rec.GetString("kind"), Available: true,
		HasCredentials: rec.GetString("secrets") != "", OwnPassword: !rec.GetBool("passwordDerived"), Gone: rec.GetBool("repoGone")}
	_ = rec.UnmarshalJSONField("config", &d.Config)
	if t := rec.GetDateTime("initialisedAt"); !t.IsZero() {
		tt := t.Time()
		d.InitialisedAt = &tt
	}
	var c CheckStatus
	if rec.UnmarshalJSONField("lastCheck", &c) == nil && !c.At.IsZero() {
		d.LastCheck = &c
	}
	var u Usage
	if rec.UnmarshalJSONField("usage", &u) == nil && !u.At.IsZero() {
		d.Usage = &u
	}
	d.Address = describe(d.Kind, d.Config)
	if d.Kind == KindUSB {
		if _, err := s.usbMount(ctx, d.Config.DiskSerial); err != nil {
			d.Available, d.Reason = false, PlainFor(d.Kind, err)
		}
	}
	return d
}

// describe is the destination's location in a short form for lists.
func describe(kind string, c DestConfig) string {
	switch kind {
	case KindLocal:
		return c.Path
	case KindUSB:
		return strings.TrimSpace(c.DiskLabel + " " + path.Join("/", c.Subdir))
	case KindS3:
		return strings.TrimSuffix(c.Endpoint, "/") + "/" + c.Bucket + prefixPath(c.Prefix)
	case KindSFTP:
		return c.User + "@" + c.Host + ":" + c.RemotePath
	case KindAzure:
		return describeAzure(c)
	}
	return ""
}

func prefixPath(p string) string {
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	return "/" + p
}

var (
	hostRe   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.\-]*[A-Za-z0-9])?$`)
	userRe   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\-]*$`)
	bucketRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-_]{1,62}$`)
	regionRe = regexp.MustCompile(`^[A-Za-z0-9\-_.]{0,40}$`)
)

// validate checks a destination's settings and returns them normalised.
func (in *DestinationInput) validate(creating bool) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return invalid("Give the destination a name.")
	}
	c := &in.Config
	switch in.Kind {
	case KindLocal:
		if !path.IsAbs(c.Path) || strings.ContainsAny(c.Path, "\x00\n") {
			return invalid("Choose a folder by its full path, for example /mnt/data/backups.")
		}
		c.Path = path.Clean(c.Path)
		if c.Path == "/" {
			return invalid("Choose a folder, not the whole disk.")
		}
		if c.Path == "/srv/yard" || strings.HasPrefix(c.Path, "/srv/yard/") {
			return invalid("Yard's own folder cannot hold its backups: they would be lost with it.")
		}
		*c = DestConfig{Path: c.Path}
	case KindUSB:
		if strings.TrimSpace(c.DiskSerial) == "" {
			return invalid("Choose a backup disk.")
		}
		sub := strings.Trim(path.Clean("/"+strings.TrimSpace(c.Subdir)), "/")
		if sub == "" {
			sub = "yard-backup"
		}
		*c = DestConfig{DiskSerial: strings.TrimSpace(c.DiskSerial), DiskLabel: c.DiskLabel, Subdir: sub}
	case KindS3:
		u, err := url.Parse(strings.TrimSpace(c.Endpoint))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != "" && u.Path != "/" || u.User != nil {
			return invalid("The endpoint is the storage's address, for example https://fsn1.your-objectstorage.com.")
		}
		if !bucketRe.MatchString(c.Bucket) {
			return invalid("Enter the bucket name.")
		}
		if !regionRe.MatchString(c.Region) {
			return invalid("The region is not valid.")
		}
		if strings.ContainsAny(c.Prefix, "\x00\n ") {
			return invalid("The folder inside the bucket cannot contain spaces.")
		}
		if creating && (in.Credentials.AccessKey == "" || in.Credentials.SecretKey == "") {
			return invalid("Enter the access key and the secret.")
		}
		*c = DestConfig{Endpoint: u.Scheme + "://" + u.Host, Bucket: c.Bucket, Region: c.Region, Prefix: strings.Trim(c.Prefix, "/")}
	case KindSFTP:
		if !hostRe.MatchString(c.Host) {
			return invalid("Enter the server's name or address.")
		}
		if !userRe.MatchString(c.User) {
			return invalid("Enter the user name.")
		}
		if c.Port == 0 {
			c.Port = 22
		}
		if c.Port < 1 || c.Port > 65535 {
			return invalid("The port is not valid.")
		}
		if !path.IsAbs(c.RemotePath) || strings.ContainsAny(c.RemotePath, "\x00\n ") {
			return invalid("Enter the folder on the server by its full path, without spaces.")
		}
		if creating && strings.TrimSpace(in.Credentials.PrivateKey) == "" {
			return invalid("Paste the private key Yard signs in with.")
		}
		*c = DestConfig{Host: c.Host, Port: c.Port, User: c.User, RemotePath: path.Clean(c.RemotePath)}
	case KindAzure:
		n, err := azureNormalise(*c)
		if err != nil {
			return err
		}
		cr, auth, err := azureCredentials(in.Credentials, creating)
		if err != nil {
			return err
		}
		n.Auth, in.Credentials = auth, cr
		*c = n
	default:
		return invalid("The kind must be local, usb, s3, sftp or azure.")
	}
	return nil
}

// usbMount finds where the backup disk with serial is mounted.
func (s *Service) usbMount(ctx context.Context, serial string) (string, error) {
	disks, err := s.o.Disks.BackupDisks(ctx)
	if err != nil {
		return "", fmt.Errorf("list backup disks: %w", err)
	}
	for _, d := range disks {
		if d.Serial == serial && d.Mount != "" {
			return d.Mount, nil
		}
	}
	return "", ErrDestinationAbsent
}

// resolved is a destination ready to run restic against.
type resolved struct {
	Repo    Repo
	cleanup func()
}

func (r resolved) Close() {
	if r.cleanup != nil {
		r.cleanup()
	}
}

// repoOf builds the restic repository for a destination's settings and credentials. The SFTP key is written to a
// temporary 0600 file that Close removes: an unsealed key never stays on disk.
func (s *Service) repoOf(ctx context.Context, kind string, c DestConfig, cred Credentials, password string) (resolved, error) {
	repo := Repo{Password: password}
	var cleanup func()
	switch kind {
	case KindLocal:
		repo.Location = s.hostPath(c.Path)
	case KindUSB:
		mount, err := s.usbMount(ctx, c.DiskSerial)
		if err != nil {
			return resolved{}, err
		}
		repo.Location = s.hostPath(path.Join(mount, c.Subdir))
	case KindS3:
		repo.Location = "s3:" + c.Endpoint + "/" + c.Bucket + prefixPath(c.Prefix)
		repo.Env = []string{"AWS_ACCESS_KEY_ID=" + cred.AccessKey, "AWS_SECRET_ACCESS_KEY=" + cred.SecretKey}
		if c.Region != "" {
			repo.Env = append(repo.Env, "AWS_DEFAULT_REGION="+c.Region)
		}
	case KindSFTP:
		dir := filepath.Join(s.o.DataRoot, "backup-cache", "keys")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return resolved{}, fmt.Errorf("key directory: %w", err)
		}
		f, err := os.CreateTemp(dir, "sftp-*")
		if err != nil {
			return resolved{}, fmt.Errorf("key file: %w", err)
		}
		cleanup = func() { _ = os.Remove(f.Name()) }
		key := strings.TrimSpace(cred.PrivateKey) + "\n"
		if _, err := f.WriteString(key); err != nil {
			f.Close()
			cleanup()
			return resolved{}, fmt.Errorf("write key file: %w", err)
		}
		if err := f.Close(); err != nil {
			cleanup()
			return resolved{}, fmt.Errorf("write key file: %w", err)
		}
		known := filepath.Join(s.o.DataRoot, "backup-cache", "known_hosts")
		// The first connection to a server remembers its host key (accept-new); a changed key is refused afterwards.
		cmd := fmt.Sprintf("ssh -i %s -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=%s -p %d %s@%s -s sftp",
			f.Name(), known, c.Port, c.User, c.Host)
		repo.Location = "sftp:" + c.User + "@" + c.Host + ":" + c.RemotePath
		repo.Options = []string{"sftp.command=" + cmd}
	case KindAzure:
		repo.Location = azureRepo(c)
		repo.Env = azureEnv(c, cred)
	default:
		return resolved{}, fmt.Errorf("unknown destination kind %q", kind)
	}
	return resolved{Repo: repo, cleanup: cleanup}, nil
}

// open resolves a stored destination.
func (s *Service) open(ctx context.Context, rec *core.Record) (resolved, error) {
	var c DestConfig
	if err := rec.UnmarshalJSONField("config", &c); err != nil {
		return resolved{}, fmt.Errorf("destination %s: bad settings: %w", rec.Id, err)
	}
	var cred Credentials
	if sealed := rec.GetString("secrets"); sealed != "" {
		plain, err := s.o.Box.Open(sealed)
		if err != nil {
			return resolved{}, fmt.Errorf("destination %s: credentials: %w", rec.Id, err)
		}
		if err := json.Unmarshal([]byte(plain), &cred); err != nil {
			return resolved{}, fmt.Errorf("destination %s: credentials: %w", rec.Id, err)
		}
	}
	pw, err := s.o.Box.Open(rec.GetString("repoPassword"))
	if err != nil {
		return resolved{}, fmt.Errorf("destination %s: repository password: %w", rec.Id, err)
	}
	return s.repoOf(ctx, rec.GetString("kind"), c, cred, pw)
}

// DerivedPassword is the repository password Yard uses unless the person brings one.
func (s *Service) DerivedPassword() string { return s.o.Box.Derive("restic-repository") }

// connect probes the repository and creates it when nothing is there yet. created is true when it initialised one.
func (s *Service) connect(ctx context.Context, r resolved, actor string, mayInit bool) (created bool, err error) {
	if locationKind(r.Repo.Location) == KindAzure {
		return s.connectAzure(ctx, r, actor, mayInit)
	}
	err = s.restic.Probe(ctx, r.Repo, actor)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrRepoMissing) || !mayInit {
		return false, err
	}
	if err := s.restic.Init(ctx, r.Repo, actor); err != nil {
		return false, err
	}
	return true, nil
}

// connectAzure is connect for Azure Blob Storage, which differs in two ways found against a real restic. A container that
// does not exist yet is not "no repository": restic keeps retrying the read for minutes, and only `init` creates a
// container, so a new destination starts with init (it reports "already initialized" for a repository that is there, and
// Yard then opens it with the password as usual). And reading is not proof that Yard may write: a SAS token with only read
// and list works for `cat config`, so the destination is also asked to take (and drop) a lock, which needs write rights.
func (s *Service) connectAzure(ctx context.Context, r resolved, actor string, mayInit bool) (created bool, err error) {
	if mayInit {
		err = s.restic.Init(ctx, r.Repo, actor)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, ErrRepoExists) {
			return false, err
		}
	}
	if err := s.restic.Probe(ctx, r.Repo, actor); err != nil {
		if errors.Is(err, ErrRepoMissing) && mayInit {
			// Raced with a delete: nothing to open, make it.
			if err := s.restic.Init(ctx, r.Repo, actor); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, err
	}
	return false, s.restic.WriteProbe(ctx, r.Repo, actor)
}

// CreateDestination validates, tests and initialises a destination, then stores it. Nothing is stored when the test fails.
func (s *Service) CreateDestination(ctx context.Context, actor string, in DestinationInput) (Destination, error) {
	if err := in.validate(true); err != nil {
		return Destination{}, err
	}
	if _, err := s.o.App.FindFirstRecordByData(ColDestinations, "name", in.Name); err == nil {
		return Destination{}, invalid("There is already a destination called %s.", in.Name)
	}
	own := strings.TrimSpace(in.RepoPassword) != ""
	pw := in.RepoPassword
	if !own {
		pw = s.DerivedPassword()
	}
	r, err := s.repoOf(ctx, in.Kind, in.Config, in.Credentials, pw)
	if err != nil {
		return Destination{}, err
	}
	defer r.Close()
	// Connecting to an existing repository must not silently create a new one next to it when the password is wrong.
	if _, err := s.connect(ctx, r, s.actorFor(actor), true); err != nil {
		return Destination{}, err
	}
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColDestinations)
	if err != nil {
		return Destination{}, err
	}
	rec := core.NewRecord(col)
	rec.Set("name", in.Name)
	rec.Set("kind", in.Kind)
	rec.Set("config", in.Config)
	rec.Set("passwordDerived", !own)
	rec.Set("initialisedAt", types.NowDateTime())
	if err := s.sealInto(rec, in.Credentials, pw); err != nil {
		return Destination{}, err
	}
	if err := s.o.App.Save(rec); err != nil {
		return Destination{}, fmt.Errorf("save destination: %w", err)
	}
	return s.destView(ctx, rec), nil
}

func (s *Service) sealInto(rec *core.Record, cred Credentials, password string) error {
	if cred != (Credentials{}) {
		b, _ := json.Marshal(cred)
		sealed, err := s.o.Box.Seal(string(b))
		if err != nil {
			return err
		}
		rec.Set("secrets", sealed)
	}
	sealedPW, err := s.o.Box.Seal(password)
	if err != nil {
		return err
	}
	rec.Set("repoPassword", sealedPW)
	return nil
}

// UpdateDestination changes a destination's name, location or credentials, and tests the result. The kind cannot change.
func (s *Service) UpdateDestination(ctx context.Context, actor, id string, in DestinationInput) (Destination, error) {
	rec, err := s.o.App.FindRecordById(ColDestinations, id)
	if err != nil {
		return Destination{}, ErrNotFound
	}
	in.Kind = rec.GetString("kind")
	if err := in.validate(false); err != nil {
		return Destination{}, err
	}
	if other, err := s.o.App.FindFirstRecordByData(ColDestinations, "name", in.Name); err == nil && other.Id != id {
		return Destination{}, invalid("There is already a destination called %s.", in.Name)
	}
	if in.Kind == KindAzure && in.Credentials == (Credentials{}) {
		// The stored key or token stays, and so does the word for which one it is.
		var old DestConfig
		_ = rec.UnmarshalJSONField("config", &old)
		in.Config.Auth = old.Auth
	}
	// Credentials left empty keep the stored ones.
	cred := in.Credentials
	if cred == (Credentials{}) {
		if sealed := rec.GetString("secrets"); sealed != "" {
			plain, err := s.o.Box.Open(sealed)
			if err != nil {
				return Destination{}, err
			}
			_ = json.Unmarshal([]byte(plain), &cred)
		}
	} else if in.Kind == KindS3 && (cred.AccessKey == "" || cred.SecretKey == "") {
		return Destination{}, invalid("Enter both the access key and the secret, or leave both empty to keep them.")
	}
	pw, err := s.o.Box.Open(rec.GetString("repoPassword"))
	if err != nil {
		return Destination{}, err
	}
	r, err := s.repoOf(ctx, in.Kind, in.Config, cred, pw)
	if err != nil {
		return Destination{}, err
	}
	defer r.Close()
	if _, err := s.connect(ctx, r, s.actorFor(actor), false); err != nil {
		return Destination{}, err
	}
	rec.Set("name", in.Name)
	rec.Set("config", in.Config)
	if in.Credentials != (Credentials{}) {
		b, _ := json.Marshal(cred)
		sealed, err := s.o.Box.Seal(string(b))
		if err != nil {
			return Destination{}, err
		}
		rec.Set("secrets", sealed)
	}
	if err := s.o.App.Save(rec); err != nil {
		return Destination{}, fmt.Errorf("save destination: %w", err)
	}
	return s.destView(ctx, rec), nil
}

// TestDestination opens the repository again and reports the result in words. A USB disk that is not connected is an
// error with its own message.
func (s *Service) TestDestination(ctx context.Context, actor, id string) error {
	rec, err := s.o.App.FindRecordById(ColDestinations, id)
	if err != nil {
		return ErrNotFound
	}
	r, err := s.open(ctx, rec)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = s.connect(ctx, r, s.actorFor(actor), false)
	s.noteReach(rec, err)
	s.emit(Change{Kind: "destination", ID: id, Status: destStatusOf(err)})
	return err
}

// DeleteDestination forgets a destination. Its data stays where it is; Yard only stops using it. A destination that
// a job still writes to is refused, so a job never silently loses a copy.
func (s *Service) DeleteDestination(id string) error {
	rec, err := s.o.App.FindRecordById(ColDestinations, id)
	if err != nil {
		return ErrNotFound
	}
	if n := s.jobsUsing(id); n > 0 {
		return invalid("%d backup job(s) still write to this destination. Remove it from them first.", n)
	}
	return s.o.App.Delete(rec)
}

// ListDestinations returns every destination.
func (s *Service) ListDestinations(ctx context.Context) ([]Destination, error) {
	recs, err := s.o.App.FindAllRecords(ColDestinations)
	if err != nil {
		return nil, err
	}
	out := make([]Destination, 0, len(recs))
	for _, r := range recs {
		d := s.destView(ctx, r)
		d.Jobs = s.jobsUsing(r.Id)
		out = append(out, d)
	}
	return out, nil
}
