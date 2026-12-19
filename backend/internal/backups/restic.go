// @file restic.go
// @description The restic wrapper: every restic command as an argv through the local hostexec runner, secrets in the environment only, `--json` everywhere, and errors sorted into plain-words kinds.
// Used by: destinations.go, run.go, retention.go, check.go, restore.go, recover.go.
//
// restic runs against /host paths inside Yard's container. The repository password and cloud credentials travel in
// Cmd.Env, which hostexec never logs or audits (the audit record holds the command line only), so they appear in no
// argv, no log and no job output.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"yard/internal/hostexec"
)

// Errors the callers (and the UI) tell apart. They wrap the original error, so errors.Is works and the details stay.
var (
	// ErrRepoMissing: nothing is at the repository location (restic exit code 10).
	ErrRepoMissing = errors.New("no backup repository at that location")
	// ErrWrongPassword: the repository exists but the password does not open it (exit code 12).
	ErrWrongPassword = errors.New("the repository password is wrong")
	// ErrLocked: another restic holds the repository (exit code 11).
	ErrLocked = errors.New("the repository is locked by another backup")
	// ErrAccess: the storage refused the credentials.
	ErrAccess = errors.New("the storage refused the credentials")
	// ErrUnreachable: the storage could not be reached.
	ErrUnreachable = errors.New("the storage could not be reached")
	// ErrNoSpace: the destination is full.
	ErrNoSpace = errors.New("the destination is full")
	// ErrRepoExists: `restic init` found a repository already there (so it was not created).
	ErrRepoExists = errors.New("a backup repository is already there")
	// The Azure ones each also wrap the general kind (ErrAccess or ErrUnreachable), so a caller that only knows the
	// general kind still treats them right, and Plain words them for Azure.
	// ErrAzurePermission: the key or SAS token is accepted but may not do this (a SAS without write, or a firewall rule).
	ErrAzurePermission = errors.New("the Azure key or SAS token may not do that")
	// ErrAzureContainer: the container is not there and could not be created.
	ErrAzureContainer = errors.New("the Azure container is missing and could not be created")
	// ErrAzureAccount: the storage account's address does not exist.
	ErrAzureAccount = errors.New("the Azure storage account was not found")
)

// Repo is one restic repository: where it is, how to open it and what it needs in the environment.
type Repo struct {
	// Location is restic's -r value: "/host/mnt/usb/yard", "s3:https://host/bucket/prefix", "sftp:user@host:/path".
	Location string
	// Password opens the repository. It goes into RESTIC_PASSWORD.
	Password string
	// Env holds credentials such as AWS_ACCESS_KEY_ID=… .
	Env []string
	// Options are `-o key=value` extended options, such as the sftp.command that carries the key file.
	Options []string
}

// Restic runs restic commands.
type Restic struct {
	// Run is the local runner (hostexec.NewLocal in production).
	Run hostexec.Runner
	// CacheDir is restic's cache, /srv/yard/backup-cache/restic.
	CacheDir string
}

// cmd builds `restic -r <loc> --cache-dir <dir> [-o …] --json <sub> <args…>`.
func (r Restic) cmd(repo Repo, actor, sub string, args ...string) hostexec.Cmd {
	argv := []string{"-r", repo.Location}
	if r.CacheDir != "" {
		argv = append(argv, "--cache-dir", r.CacheDir)
	}
	for _, o := range repo.Options {
		argv = append(argv, "-o", o)
	}
	argv = append(argv, "--json")
	switch sub {
	case "cat", "init":
		// Opening a repository to see whether it is there must not queue behind a check or a prune.
		if sub == "cat" {
			argv = append(argv, "--no-lock")
		}
	default:
		// Yard's own work on one destination (a run, the monthly check, a restore) overlaps: wait for the lock instead of failing.
		argv = append(argv, "--retry-lock", LockWait)
	}
	argv = append(argv, sub)
	argv = append(argv, args...)
	env := append([]string{"RESTIC_PASSWORD=" + repo.Password, "RESTIC_PROGRESS_FPS=0.2"}, repo.Env...)
	return hostexec.Cmd{Name: "restic", Args: argv, Env: env, Actor: actor}
}

// run executes c and sorts a failure into one of the error kinds.
func (r Restic) run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	res, err := r.Run.Run(ctx, c)
	if err != nil {
		kind := ""
		if len(c.Args) > 1 && c.Args[0] == "-r" {
			kind = locationKind(c.Args[1])
		}
		return res, &kindError{kind: kind, err: classify(err, res)}
	}
	return res, nil
}

// classify wraps err in the sentinel that says what went wrong, judged by restic's exit code and its message.
func classify(err error, res hostexec.Result) error {
	var ee *hostexec.ExitError
	if !errors.As(err, &ee) {
		return err
	}
	msg := strings.ToLower(ee.Stderr + string(res.Stdout))
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(msg, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("repository master key and config already initialized"):
		return fmt.Errorf("%w: %w", ErrRepoExists, err)
	case has(".blob.") && has("no such host"):
		// The address is <account>.blob.<suffix>: a name Azure does not know looks like this.
		return fmt.Errorf("%w: %w: %w", ErrAzureAccount, ErrUnreachable, err)
	case has("authenticationfailed", "server failed to authenticate the request", "invalidauthenticationinfo"):
		// restic's Azure backend prints the response's error code; a wrong key or an expired or damaged SAS token is this one.
		return fmt.Errorf("%w: %w", ErrAccess, err)
	case has("container.create"), has("containernotfound"):
		return fmt.Errorf("%w: %w: %w", ErrAzureContainer, ErrAccess, err)
	case has("authorizationpermissionmismatch", "not authorized to perform this operation", "authorizationfailure"):
		return fmt.Errorf("%w: %w: %w", ErrAzurePermission, ErrAccess, err)
	case ee.Code == 10 || has("repository does not exist", "is there a repository at the following location"):
		return fmt.Errorf("%w: %w", ErrRepoMissing, err)
	case ee.Code == 12 || has("wrong password", "no key found"):
		return fmt.Errorf("%w: %w", ErrWrongPassword, err)
	case ee.Code == 11 || has("unable to create lock", "repository is already locked"):
		return fmt.Errorf("%w: %w", ErrLocked, err)
	case has("accessdenied", "access denied", "invalidaccesskeyid", "signaturedoesnotmatch", "403 forbidden", "401 unauthorized", "permission denied (publickey", "unable to authenticate", "no supported methods remain", "authentication failed", "nosuchbucket", "no such bucket"):
		return fmt.Errorf("%w: %w", ErrAccess, err)
	case has("no space left", "quota exceeded", "disk quota"):
		return fmt.Errorf("%w: %w", ErrNoSpace, err)
	case has("connection refused", "no such host", "i/o timeout", "network is unreachable", "no route to host", "connection reset", "tls:", "ssh: connect", "could not resolve", "connection timed out", "dial tcp"):
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return err
}

// kindError remembers what kind of storage a restic failure came from, so Plain can word it for that storage.
type kindError struct {
	kind string
	err  error
}

func (e *kindError) Error() string { return e.err.Error() }
func (e *kindError) Unwrap() error { return e.err }

// locationKind guesses the destination kind from restic's -r value. A path is a disk or folder; USB and local share it.
func locationKind(loc string) string {
	switch {
	case strings.HasPrefix(loc, "s3:"):
		return KindS3
	case strings.HasPrefix(loc, "sftp:"):
		return KindSFTP
	case strings.HasPrefix(loc, "azure:"):
		return KindAzure
	}
	return KindLocal
}

// Plain turns an error from this package into a sentence for a person, naming what to do. The details stay in the
// job log; this is what the status of a job shows. The wording follows the kind of storage the error came from.
func Plain(err error) string {
	var ke *kindError
	kind := ""
	if errors.As(err, &ke) {
		kind = ke.kind
	}
	return PlainFor(kind, err)
}

// PlainFor is Plain for a destination of a known kind (local, usb, s3, sftp, azure); "" falls back to what the error carries.
func PlainFor(kind string, err error) string {
	if kind == "" {
		var ke *kindError
		if errors.As(err, &ke) {
			kind = ke.kind
		}
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrWrongPassword):
		return "The backup repository did not open with Yard's password. If this destination was used before, enter its original password."
	case errors.Is(err, ErrAzureAccount):
		return "Azure does not know a storage account with that name. Check the name, and the endpoint suffix if you set one. If both are right, this server may have no internet."
	case errors.Is(err, ErrAzureContainer):
		return "The container does not exist and Yard could not create it. Create the container in the Azure portal, or use an account key (or a SAS token that may create containers) so Yard can."
	case errors.Is(err, ErrAzurePermission):
		return "Azure accepted the key or SAS token, but it may not do this. A SAS token needs read, add, create, write, delete and list on the container's files, and the storage account's network settings must let this server in."
	case errors.Is(err, ErrAccess):
		switch kind {
		case KindAzure:
			return "Azure did not accept the key or SAS token. Check the account name and the key (Azure portal: Storage account, Security + networking, Access keys), or that the SAS token has not expired."
		case KindSFTP:
			return "The server refused Yard's login. Check the host and port, the user name, that Yard's key is allowed on the server (authorized_keys), and that the folder path exists and is writable by that user."
		case KindLocal, KindUSB:
			return "Yard is not allowed to write to that folder. Check its permissions."
		case KindS3:
			return "The storage refused Yard's credentials. Check the access key, the secret and the bucket name."
		}
		return "The storage refused Yard's credentials. Check them and the location."
	case errors.Is(err, ErrUnreachable):
		switch kind {
		case KindSFTP:
			return "Yard could not reach the server. Check its address and port and that it is on."
		case KindLocal, KindUSB:
			return "Yard could not reach the backup location. Check that the disk or folder is there."
		case KindAzure:
			return "Yard could not reach Azure. Check that this server has internet access and that nothing blocks it."
		}
		return "Yard could not reach the storage. Check the address and that the network is up."
	case errors.Is(err, ErrNoSpace):
		switch kind {
		case KindUSB:
			return "The backup disk is full. Free some space or change the retention to keep fewer restore points."
		case KindLocal:
			return "The disk holding that folder is full. Free some space or change the retention to keep fewer restore points."
		}
		return "The destination is full. Free some space or change the retention to keep fewer restore points."
	case errors.Is(err, ErrLocked):
		return "Another backup is using this destination. Yard will try again at the next run."
	case errors.Is(err, ErrRepoMissing):
		return "The backups at this destination are gone. Open it and choose Start again to make new ones there."
	case errors.Is(err, ErrDestinationAbsent):
		return "The backup disk is not connected. Yard will back up when it is back."
	}
	var ee *hostexec.ExitError
	if errors.As(err, &ee) {
		if line := resticMessage(ee.Stderr); line != "" {
			return "The backup tool reported a problem: " + truncate(line, 240)
		}
	}
	return truncate(err.Error(), 300)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Probe checks that repo can be opened (`restic cat config`).
func (r Restic) Probe(ctx context.Context, repo Repo, actor string) error {
	return r.short(ctx, r.cmd(repo, actor, "cat", "config"))
}

// Init creates the repository.
func (r Restic) Init(ctx context.Context, repo Repo, actor string) error {
	return r.short(ctx, r.cmd(repo, actor, "init"))
}

// WriteProbe checks that Yard may write to the repository: `restic snapshots --latest 1` takes a lock, which is a small
// file that is written and removed again, so a key or SAS token that can only read fails here with its own error.
func (r Restic) WriteProbe(ctx context.Context, repo Repo, actor string) error {
	return r.short(ctx, r.cmd(repo, actor, "snapshots", "--latest", "1"))
}

// ConnectTimeout bounds the commands that only open a repository. restic retries a dead endpoint with growing pauses for
// many minutes, so an S3 address nobody listens on would make the destination form hang.
var ConnectTimeout = 45 * time.Second

// LockWait is how long restic waits for a repository lock that another of Yard's operations holds (`restic check` and prune lock it exclusively).
const LockWait = "10m"

// short runs a quick command with ConnectTimeout; running out of time reads as an unreachable storage.
func (r Restic) short(ctx context.Context, c hostexec.Cmd) error {
	cctx, cancel := context.WithTimeout(ctx, ConnectTimeout)
	defer cancel()
	_, err := r.run(cctx, c)
	if err != nil && cctx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		// restic's Azure backend retries a missing container, a missing account and a dead address for minutes; what it
		// printed meanwhile says which, so a timeout that carries one of those messages is worded for it.
		if errors.Is(err, ErrAzureContainer) || errors.Is(err, ErrAzureAccount) {
			return err
		}
		return fmt.Errorf("%w: no answer within %s: %w", ErrUnreachable, ConnectTimeout, err)
	}
	return err
}

// BackupSpec says what one snapshot holds.
type BackupSpec struct {
	Paths []string
	Tags  []string
	// Excludes are restic --exclude patterns.
	Excludes []string
	// Host groups snapshots; Yard uses one name on every box so a rebuilt box continues the history.
	Host       string
	OnProgress func(Progress)
}

// SnapshotHost is the host name Yard gives every snapshot.
const SnapshotHost = "yard"

// Backup makes one snapshot. A snapshot with unreadable files (restic exit code 3) is returned with its Errors set
// and a nil error: the restore point exists and the job reports the files it missed.
func (r Restic) Backup(ctx context.Context, repo Repo, actor string, spec BackupSpec) (BackupResult, error) {
	args := []string{"--host", cmp(spec.Host, SnapshotHost)}
	for _, t := range spec.Tags {
		args = append(args, "--tag", t)
	}
	for _, e := range spec.Excludes {
		args = append(args, "--exclude", e)
	}
	args = append(args, "--")
	args = append(args, spec.Paths...)
	c := r.cmd(repo, actor, "backup", args...)
	if spec.OnProgress != nil {
		c.OnStdoutLine = func(line []byte) {
			if p, ok := ParseProgress(line); ok {
				spec.OnProgress(p)
			}
		}
	}
	res, err := r.run(ctx, c)
	var ee *hostexec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.Code == 3) {
		return BackupResult{}, err
	}
	out, perr := ParseBackup(res.Stdout)
	if perr != nil {
		return out, fmt.Errorf("%w (%s)", perr, truncate(strings.TrimSpace(string(res.Stderr)), 200))
	}
	return out, nil
}

func cmp(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Snapshots lists the repository's restore points, optionally only those that carry every tag in tags.
func (r Restic) Snapshots(ctx context.Context, repo Repo, actor string, tags ...string) ([]Snapshot, error) {
	args := []string{}
	for _, t := range tags {
		args = append(args, "--tag", t)
	}
	res, err := r.run(ctx, r.cmd(repo, actor, "snapshots", args...))
	if err != nil {
		return nil, err
	}
	return ParseSnapshots(res.Stdout)
}

// Ls lists the direct children of dir in a snapshot.
func (r Restic) Ls(ctx context.Context, repo Repo, actor, snapshot, dir string) ([]Node, error) {
	res, err := r.run(ctx, r.cmd(repo, actor, "ls", snapshot, dir))
	if err != nil {
		return nil, err
	}
	return ParseLs(res.Stdout, dir), nil
}

// Check verifies the repository's structure and reads about subsetPercent of its data; 0 reads none.
func (r Restic) Check(ctx context.Context, repo Repo, actor string, subsetPercent int) (CheckResult, error) {
	args := []string{}
	if subsetPercent > 0 {
		args = append(args, "--read-data-subset="+strconv.Itoa(subsetPercent)+"%")
	}
	res, err := r.run(ctx, r.cmd(repo, actor, "check", args...))
	var ee *hostexec.ExitError
	if err != nil {
		if errors.As(err, &ee) && ee.Code == 1 {
			// Exit 1 is "the check found problems", not "the check could not run".
			return ParseCheck(append(res.Stdout, res.Stderr...), 1), nil
		}
		return CheckResult{}, err
	}
	return ParseCheck(res.Stdout, 0), nil
}

// Retention is how many restore points to keep.
type Retention struct {
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

// Valid is true when the retention keeps something: a job that keeps nothing would delete every restore point.
func (r Retention) Valid() bool {
	return r.Daily >= 0 && r.Weekly >= 0 && r.Monthly >= 0 && r.Daily+r.Weekly+r.Monthly > 0 &&
		r.Daily <= 3650 && r.Weekly <= 520 && r.Monthly <= 120
}

// Forget applies retention to the snapshots that carry tag and removes what is no longer referenced (`forget --prune`).
// Snapshots are grouped by their tags, so every app and folder keeps its own history.
func (r Restic) Forget(ctx context.Context, repo Repo, actor, tag string, keep Retention) (ForgetResult, error) {
	if !keep.Valid() {
		return ForgetResult{}, errors.New("refusing to forget with a retention that keeps nothing")
	}
	args := []string{"--tag", tag, "--group-by", "tags", "--prune"}
	for _, k := range []struct {
		flag string
		n    int
	}{{"--keep-daily", keep.Daily}, {"--keep-weekly", keep.Weekly}, {"--keep-monthly", keep.Monthly}} {
		if k.n > 0 {
			args = append(args, k.flag, strconv.Itoa(k.n))
		}
	}
	res, err := r.run(ctx, r.cmd(repo, actor, "forget", args...))
	if err != nil {
		return ForgetResult{}, err
	}
	return ParseForget(res.Stdout)
}

// Stats reports how much space the repository takes.
func (r Restic) Stats(ctx context.Context, repo Repo, actor string) (Stats, error) {
	res, err := r.run(ctx, r.cmd(repo, actor, "stats", "--mode", "raw-data"))
	if err != nil {
		return Stats{}, err
	}
	return ParseStats(res.Stdout)
}

// Restore writes the includes (or everything, when empty) of a snapshot under target. A snapshot's paths are
// absolute, so target "/" puts files back where they were.
func (r Restic) Restore(ctx context.Context, repo Repo, actor, snapshot, target string, includes []string, onProgress func(Progress)) (RestoreSummary, error) {
	args := []string{snapshot, "--target", target}
	for _, inc := range includes {
		args = append(args, "--include", inc)
	}
	c := r.cmd(repo, actor, "restore", args...)
	if onProgress != nil {
		c.OnStdoutLine = func(line []byte) {
			if p, ok := ParseProgress(line); ok {
				onProgress(p)
			}
		}
	}
	res, err := r.run(ctx, c)
	if err != nil {
		return RestoreSummary{}, err
	}
	return ParseRestore(res.Stdout), nil
}

// ForgetLast keeps only the newest n snapshots that carry all of tags (comma-joined into one restic filter) and
// prunes the rest. The pre-update restore points use it so they do not pile up.
func (r Restic) ForgetLast(ctx context.Context, repo Repo, actor string, tags []string, n int) (ForgetResult, error) {
	if n < 1 {
		return ForgetResult{}, errors.New("refusing to forget with a retention that keeps nothing")
	}
	args := []string{"--tag", strings.Join(tags, ","), "--group-by", "tags", "--keep-last", strconv.Itoa(n), "--prune"}
	res, err := r.run(ctx, r.cmd(repo, actor, "forget", args...))
	if err != nil {
		return ForgetResult{}, err
	}
	return ParseForget(res.Stdout)
}

// resticMessage is the sentence restic reported. With --json its error is one JSON object whose message may span lines
// (the repository location follows the "Fatal:" line); a plain text error is read from its last line.
func resticMessage(stderr string) string {
	s := strings.TrimSpace(stderr)
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var m struct {
			Type    string `json:"message_type"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(l), &m) == nil && m.Type == "exit_error" && m.Message != "" {
			return strings.Join(strings.Fields(m.Message), " ")
		}
	}
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

// RestoreInto restores one path of a snapshot so that it lands directly in target (target/<name>), without the
// /host/... folders restic stores. It restores from the snapshot's parent-folder view (`<snapshot>:<dir>`) and
// includes only the item itself, which restic then reads relative to that folder.
func (r Restic) RestoreInto(ctx context.Context, repo Repo, actor, snapshot, target, abs string, onProgress func(Progress)) (RestoreSummary, error) {
	dir, name := path.Split(abs)
	if dir = strings.TrimSuffix(dir, "/"); dir == "" {
		dir = "/"
	}
	args := []string{snapshot + ":" + dir, "--target", target, "--include", "/" + name}
	c := r.cmd(repo, actor, "restore", args...)
	if onProgress != nil {
		c.OnStdoutLine = func(line []byte) {
			if p, ok := ParseProgress(line); ok {
				onProgress(p)
			}
		}
	}
	res, err := r.run(ctx, c)
	if err != nil {
		return RestoreSummary{}, err
	}
	return ParseRestore(res.Stdout), nil
}

// DumpPath streams one file or folder of a snapshot to w: a file as it is, a folder as a zip whose entries start with
// the folder's own name. It uses restic's snapshot:folder form, so the archive holds docs/… and not the host path.
func (r Restic) DumpPath(ctx context.Context, repo Repo, actor, snapshot, abs string, folder bool, w io.Writer) error {
	dir, name := path.Split(abs)
	if dir = strings.TrimSuffix(dir, "/"); dir == "" {
		dir = "/"
	}
	args := []string{snapshot + ":" + dir, "/" + name}
	if folder {
		args = append([]string{"--archive", "zip"}, args...)
	}
	c := r.cmd(repo, actor, "dump", args...)
	c.Stdout = w
	_, err := r.run(ctx, c)
	return err
}

// Dump writes one file of a snapshot to w as it is read, never holding it in memory (`restic dump`).
func (r Restic) Dump(ctx context.Context, repo Repo, actor, snapshot, file string, w io.Writer) error {
	c := r.cmd(repo, actor, "dump", snapshot, file)
	c.Stdout = w
	_, err := r.run(ctx, c)
	return err
}

// RestoreIncludeFile restores the paths listed in includeFile (one absolute snapshot path per line) under target in one
// call, each below target at its full snapshot path, so a restore of many files reads the repository once.
func (r Restic) RestoreIncludeFile(ctx context.Context, repo Repo, actor, snapshot, target, includeFile string) (RestoreSummary, error) {
	res, err := r.run(ctx, r.cmd(repo, actor, "restore", snapshot, "--target", target, "--include-file", includeFile))
	if err != nil {
		return RestoreSummary{}, err
	}
	return ParseRestore(res.Stdout), nil
}
