// @file azure_test.go
// @description Azure Blob Storage destinations: strict validation of every field with hostile values, the restic repository string and environment for a key and for a SAS token (secrets only in the environment), the words for what Azure answers (from real restic 0.19.1 stderr in testdata/azure), every place that switches on the kind, sealing, the API never returning secrets, and opening an existing repository with the recovery key.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
)

// azKey is a well-formed account key (64 random-looking bytes in base64, as Azure's are).
const azKey = "dGhpcyBpcyBhIGZha2UgYXp1cmUgYWNjb3VudCBrZXkgZm9yIHRlc3RzIG9ubHksIG5vdCByZWFsIQ=="

// azSAS is an account SAS token as the portal shows it.
const azSAS = "sv=2022-11-02&ss=b&srt=sco&sp=rwdlacx&se=2027-01-01T00:00:00Z&st=2026-12-01T00:00:00Z&spr=https&sig=abc%2BDEF%3D"

func azInput(mods ...func(*DestinationInput)) DestinationInput {
	in := DestinationInput{Name: "Azure", Kind: KindAzure,
		Config:      DestConfig{Account: "myhomebackup", Container: "yard-backup", Folder: "home"},
		Credentials: Credentials{AccountKey: azKey}}
	for _, m := range mods {
		if m != nil {
			m(&in)
		}
	}
	return in
}

func TestAzureValidationAcceptsGoodAndRefusesHostileValues(t *testing.T) {
	good := []DestinationInput{
		azInput(),
		azInput(func(in *DestinationInput) { in.Config.Folder = "" }),
		azInput(func(in *DestinationInput) { in.Config.Folder = "/a/b-c/d_e.f/" }),
		azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} }),
		azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: "?" + azSAS} }),
		azInput(func(in *DestinationInput) { in.Config.EndpointSuffix = "core.chinacloudapi.cn" }),
		azInput(func(in *DestinationInput) {
			in.Config.EndpointSuffix, in.Config.CustomEndpoint = "local.azurestack.example:8443", true
		}),
		azInput(func(in *DestinationInput) { in.Config.Account, in.Config.Container = "abc", "a1b" }),
	}
	for i, in := range good {
		if err := in.validate(true); err != nil {
			t.Errorf("good %d: %v", i, err)
		}
	}
	long := strings.Repeat("a", 64)
	bad := map[string]func(*DestinationInput){
		"account too short":             func(in *DestinationInput) { in.Config.Account = "ab" },
		"account too long":              func(in *DestinationInput) { in.Config.Account = strings.Repeat("a", 25) },
		"account upper case":            func(in *DestinationInput) { in.Config.Account = "MyAccount" },
		"account hyphen":                func(in *DestinationInput) { in.Config.Account = "my-account" },
		"account injection":             func(in *DestinationInput) { in.Config.Account = "acct.evil.com/x" },
		"account empty":                 func(in *DestinationInput) { in.Config.Account = "" },
		"container too short":           func(in *DestinationInput) { in.Config.Container = "ab" },
		"container too long":            func(in *DestinationInput) { in.Config.Container = long },
		"container upper":               func(in *DestinationInput) { in.Config.Container = "Yard" },
		"container double hyphen":       func(in *DestinationInput) { in.Config.Container = "yard--backup" },
		"container leading hyphen":      func(in *DestinationInput) { in.Config.Container = "-yard" },
		"container trailing":            func(in *DestinationInput) { in.Config.Container = "yard-" },
		"container underscore":          func(in *DestinationInput) { in.Config.Container = "yard_backup" },
		"container colon":               func(in *DestinationInput) { in.Config.Container = "yard:x" },
		"container slash":               func(in *DestinationInput) { in.Config.Container = "yard/x" },
		"folder dotdot":                 func(in *DestinationInput) { in.Config.Folder = "a/../b" },
		"folder dot":                    func(in *DestinationInput) { in.Config.Folder = "a/./b" },
		"folder empty part":             func(in *DestinationInput) { in.Config.Folder = "a//b" },
		"folder space":                  func(in *DestinationInput) { in.Config.Folder = "my backups" },
		"folder backslash":              func(in *DestinationInput) { in.Config.Folder = `a\b` },
		"folder newline":                func(in *DestinationInput) { in.Config.Folder = "a\nb" },
		"folder colon":                  func(in *DestinationInput) { in.Config.Folder = "a:b" },
		"folder leading dash":           func(in *DestinationInput) { in.Config.Folder = "-oEvil" },
		"folder too long":               func(in *DestinationInput) { in.Config.Folder = strings.Repeat("a/", 101) },
		"suffix not azure, unconfirmed": func(in *DestinationInput) { in.Config.EndpointSuffix = "core.windows.net.evil.example" },
		"suffix typo, unconfirmed":      func(in *DestinationInput) { in.Config.EndpointSuffix = "core.windows.nett" },
		"suffix slash":                  func(in *DestinationInput) { in.Config.EndpointSuffix = "evil.com/x" },
		"suffix at":                     func(in *DestinationInput) { in.Config.EndpointSuffix = "a@evil.com" },
		"suffix no dot":                 func(in *DestinationInput) { in.Config.EndpointSuffix = "localhost" },
		"suffix space":                  func(in *DestinationInput) { in.Config.EndpointSuffix = "a b.com" },
		"suffix bad port":               func(in *DestinationInput) { in.Config.EndpointSuffix = "a.com:99999" },
		"suffix port 0":                 func(in *DestinationInput) { in.Config.EndpointSuffix = "a.com:0" },
		"suffix port word":              func(in *DestinationInput) { in.Config.EndpointSuffix = "a.com:http" },
		"suffix query":                  func(in *DestinationInput) { in.Config.EndpointSuffix = "a.com?x=1" },
		"key not base64":                func(in *DestinationInput) { in.Credentials.AccountKey = "not base64 at all!" },
		"key too short":                 func(in *DestinationInput) { in.Credentials.AccountKey = "YWJj" },
		"key with newline":              func(in *DestinationInput) { in.Credentials.AccountKey = azKey[:8] + "\n" + azKey[8:] },
		"key too long":                  func(in *DestinationInput) { in.Credentials.AccountKey = strings.Repeat("QUJD", 100) },
		"both":                          func(in *DestinationInput) { in.Credentials.SasToken = azSAS },
		"neither":                       func(in *DestinationInput) { in.Credentials = Credentials{} },
		"sas url": func(in *DestinationInput) {
			in.Credentials = Credentials{SasToken: "https://a.blob.core.windows.net/c?" + azSAS}
		},
		"sas space": func(in *DestinationInput) { in.Credentials = Credentials{SasToken: "sv=2022-11-02&sig=a b"} },
		"sas newline": func(in *DestinationInput) {
			in.Credentials = Credentials{SasToken: "sv=2022-11-02&sig=ab\nAZURE_ACCOUNT_KEY=x"}
		},
		"sas no sig":     func(in *DestinationInput) { in.Credentials = Credentials{SasToken: "sv=2022-11-02&sp=r"} },
		"sas no version": func(in *DestinationInput) { in.Credentials = Credentials{SasToken: "sig=abc"} },
		"sas quote":      func(in *DestinationInput) { in.Credentials = Credentials{SasToken: `sv=1&sig="x"`} },
		"sas too long": func(in *DestinationInput) {
			in.Credentials = Credentials{SasToken: "sv=1&sig=" + strings.Repeat("a", 2600)}
		},
		"sas semicolon": func(in *DestinationInput) { in.Credentials = Credentials{SasToken: "sv=1&sig=a;b"} },
	}
	for name, mod := range bad {
		in := azInput(mod)
		var inv *Invalid
		if err := in.validate(true); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// On an update, no credentials means "keep the stored ones"; a key and a SAS together is still wrong.
	keep := azInput(func(in *DestinationInput) { in.Credentials = Credentials{} })
	if err := keep.validate(false); err != nil {
		t.Errorf("keep: %v", err)
	}
	// Normalising: the default suffix is not stored, a leading ? and slashes are dropped, the choice is recorded.
	in := azInput(func(in *DestinationInput) {
		in.Config.EndpointSuffix = "Core.Windows.NET"
		in.Config.Folder = "/home/"
		in.Credentials = Credentials{SasToken: " ?" + azSAS + " "}
	})
	if err := in.validate(true); err != nil {
		t.Fatal(err)
	}
	if in.Config.EndpointSuffix != "" || in.Config.Folder != "home" || in.Config.Auth != AzureAuthSAS || in.Credentials.SasToken != azSAS {
		t.Errorf("normalised %+v %+v", in.Config, in.Credentials)
	}
	// A confirmed custom endpoint is kept; the flag is dropped when the suffix is Azure's own (or empty).
	cust := azInput(func(in *DestinationInput) {
		in.Config.EndpointSuffix, in.Config.CustomEndpoint = "azure.example.org", true
	})
	if err := cust.validate(true); err != nil || !cust.Config.CustomEndpoint || cust.Config.EndpointSuffix != "azure.example.org" {
		t.Errorf("custom: %v %+v", err, cust.Config)
	}
	known := azInput(func(in *DestinationInput) {
		in.Config.EndpointSuffix, in.Config.CustomEndpoint = "core.usgovcloudapi.net", true
	})
	if err := known.validate(true); err != nil || known.Config.CustomEndpoint {
		t.Errorf("known suffix keeps the flag: %v %+v", err, known.Config)
	}
	// A client cannot choose the Auth word itself.
	forged := azInput(func(in *DestinationInput) { in.Config.Auth = "sas" })
	_ = forged.validate(true)
	if forged.Config.Auth != AzureAuthKey {
		t.Errorf("auth follows the credentials: %q", forged.Config.Auth)
	}
}

func TestAzureRepositoryStringAndEnvironmentForKeyAndForSAS(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mod    func(*DestinationInput)
		secret string
		envVar string
		other  string
	}{
		{"key", nil, azKey, "AZURE_ACCOUNT_KEY", "AZURE_ACCOUNT_SAS"},
		{"sas", func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} }, azSAS, "AZURE_ACCOUNT_SAS", "AZURE_ACCOUNT_KEY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			in := azInput(tc.mod)
			in.Config.EndpointSuffix = "core.chinacloudapi.cn"
			d, err := h.svc.CreateDestination(context.Background(), "user:a", in)
			if err != nil {
				t.Fatal(err)
			}
			loc := "azure:yard-backup:/home"
			if h.fr.Snapshots(loc) != 0 {
				t.Fatal("the repository was not initialised at " + loc)
			}
			// A new destination starts with init (the container may not exist yet), not with a read that would retry.
			if len(h.resticCalls("init")) != 1 || len(h.resticCalls("cat")) != 0 {
				t.Errorf("init=%d cat=%d", len(h.resticCalls("init")), len(h.resticCalls("cat")))
			}
			for _, c := range h.local.Calls() {
				joined := strings.Join(c.Args, " ") + " " + c.Line()
				if strings.Contains(joined, tc.secret) || strings.Contains(joined, h.svc.DerivedPassword()) {
					t.Errorf("a secret is in the command line: %s", joined)
				}
				if strings.Contains(joined, "access-tier") {
					t.Errorf("no access tier is ever chosen: %s", joined)
				}
				if !slices.Contains(c.Args, loc) {
					t.Errorf("repository string: %v", c.Args)
				}
				if !slices.Contains(c.Env, tc.envVar+"="+tc.secret) || !slices.Contains(c.Env, "AZURE_ACCOUNT_NAME=myhomebackup") || !slices.Contains(c.Env, "AZURE_ENDPOINT_SUFFIX=core.chinacloudapi.cn") {
					t.Errorf("env %v", c.Env)
				}
				for _, e := range c.Env {
					if strings.HasPrefix(e, tc.other+"=") || strings.HasPrefix(e, "AZURE_FORCE_CLI") || strings.HasPrefix(e, "AZURE_CLIENT") {
						t.Errorf("only one credential may be set, and no ambient identity: %s", e)
					}
				}
			}
			// Sealed like the S3 secret: not in the record's config, a v1: blob in secrets, and the API view has none of it.
			rec, _ := h.app.FindRecordById(ColDestinations, d.ID)
			for _, f := range []string{"secrets", "repoPassword", "config"} {
				if strings.Contains(rec.GetString(f), tc.secret) || strings.Contains(rec.GetString(f), h.svc.DerivedPassword()) {
					t.Errorf("%s holds a plain secret: %s", f, rec.GetString(f))
				}
			}
			if !strings.HasPrefix(rec.GetString("secrets"), "v1:") {
				t.Error("the key or token must be sealed")
			}
			if d.Address != "myhomebackup/yard-backup/home" || !d.HasCredentials {
				t.Errorf("view %+v", d)
			}
			// Opening it later (a backup run, the check, a restore) gives the same repository and environment.
			r, err := h.svc.open(context.Background(), rec)
			if err != nil {
				t.Fatal(err)
			}
			if r.Repo.Location != loc || !slices.Contains(r.Repo.Env, tc.envVar+"="+tc.secret) || len(r.Repo.Options) != 0 {
				t.Errorf("open: %+v", r.Repo)
			}
		})
	}
}

func TestAzureRepositoryWithoutFolderIsTheContainerRoot(t *testing.T) {
	if got := azureRepo(DestConfig{Container: "yard-backup"}); got != "azure:yard-backup:/" {
		t.Errorf("%q", got)
	}
}

// stderrOf reads a captured real restic 0.19.1 stderr.
func stderrOf(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "azure", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAzureErrorSentencesFromRealResticStderr(t *testing.T) {
	// Each file is what restic 0.19.1 printed against Azurite (or against Azure's DNS) for that situation.
	// code -1 is a process that Yard's 45-second limit stopped while restic was still retrying.
	for _, tc := range []struct {
		file    string
		code    int
		is      []error
		isNot   []error
		contain []string
	}{
		{"wrong-key.txt", 1, []error{ErrAccess}, []error{ErrAzurePermission, ErrAzureContainer, ErrUnreachable}, []string{"key or SAS token", "Access keys"}},
		{"bad-sas.txt", 1, []error{ErrAccess}, []error{ErrAzurePermission, ErrAzureContainer}, []string{"SAS token has not expired"}},
		{"sas-read-only.txt", 1, []error{ErrAzurePermission, ErrAccess}, []error{ErrAzureContainer}, []string{"read, add, create, write, delete and list", "network settings"}},
		{"container-sas-cannot-create.txt", 1, []error{ErrAzurePermission}, []error{ErrAzureContainer}, []string{"may not do this"}},
		{"sas-cannot-create-container.txt", 1, []error{ErrAzureContainer, ErrAccess}, []error{ErrAzurePermission}, []string{"container does not exist", "could not create it"}},
		{"container-missing.txt", -1, []error{ErrAzureContainer}, nil, []string{"container does not exist"}},
		{"unknown-account.txt", -1, []error{ErrAzureAccount, ErrUnreachable}, []error{ErrAccess}, []string{"a storage account", "no internet"}},
		{"no-network.txt", -1, []error{ErrUnreachable}, []error{ErrAzureAccount, ErrAccess}, []string{"could not reach Azure", "internet"}},
		{"connection-refused.txt", -1, []error{ErrUnreachable}, []error{ErrAzureAccount}, []string{"could not reach Azure"}},
		{"wrong-password.txt", 12, []error{ErrWrongPassword}, []error{ErrAccess}, []string{"did not open with Yard's password"}},
		{"already-initialized.txt", 1, []error{ErrRepoExists}, []error{ErrAccess, ErrWrongPassword}, nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			h := newHarness(t)
			stderr := stderrOf(t, tc.file)
			h.fr.Fail = func(hostexec.Cmd, string) *hostexec.Answer {
				return &hostexec.Answer{ExitCode: tc.code, Stderr: stderr}
			}
			r := Restic{Run: h.local}
			err := r.Probe(context.Background(), Repo{Location: "azure:yard-backup:/home", Password: "x"}, "t")
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range tc.is {
				if !errors.Is(err, want) {
					t.Errorf("not %v: %v", want, err)
				}
			}
			for _, not := range tc.isNot {
				if errors.Is(err, not) {
					t.Errorf("must not be %v", not)
				}
			}
			got := Plain(err)
			for _, want := range tc.contain {
				if !strings.Contains(got, want) {
					t.Errorf("%q lacks %q", got, want)
				}
			}
			// Azure's words are never S3's or SFTP's.
			for _, not := range []string{"bucket", "access key id", "secret", "authorized_keys", "private key", "user name"} {
				if strings.Contains(strings.ToLower(got), not) {
					t.Errorf("%q has the word %q of another storage", got, not)
				}
			}
			// No secret ever reaches a sentence: the stderr carries a URL but never a key.
			if strings.Contains(got, azKey) || strings.Contains(got, "sig=") {
				t.Errorf("secret in %q", got)
			}
		})
	}
}

func TestAzureTimeoutKeepsWhatRestingSaidWhileRetrying(t *testing.T) {
	// A missing container makes restic retry for minutes. When Yard's limit ends it, the container sentence is kept
	// instead of the generic "could not reach", and a plain dead address stays "could not reach".
	h := newHarness(t)
	old := ConnectTimeout
	ConnectTimeout = 30 * time.Millisecond
	defer func() { ConnectTimeout = old }()
	h.local.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) { return hostexec.Answer{}, false })
	for file, want := range map[string]error{"container-missing.txt": ErrAzureContainer, "unknown-account.txt": ErrAzureAccount, "no-network.txt": ErrUnreachable} {
		stderr := stderrOf(t, file)
		h.fr.Fail = func(c hostexec.Cmd, _ string) *hostexec.Answer {
			time.Sleep(80 * time.Millisecond)
			return &hostexec.Answer{ExitCode: -1, Stderr: stderr}
		}
		err := Restic{Run: h.local}.Probe(context.Background(), Repo{Location: "azure:c:/", Password: "x"}, "t")
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestAzureEveryKindSwitchHandlesAzure(t *testing.T) {
	c := DestConfig{Account: "myhomebackup", Container: "yard-backup", Folder: "home"}
	if got := describe(KindAzure, c); got != "myhomebackup/yard-backup/home" {
		t.Errorf("describe %q", got)
	}
	if got := describe(KindAzure, DestConfig{Account: "a1b", Container: "c1d"}); got != "a1b/c1d" {
		t.Errorf("describe %q", got)
	}
	if locationKind("azure:yard-backup:/home") != KindAzure || locationKind("s3:https://x/b") != KindS3 || locationKind("/host/mnt/x") != KindLocal {
		t.Error("locationKind")
	}
	if !offsite(KindAzure) || !offsite(KindS3) || !offsite(KindSFTP) || offsite(KindLocal) || offsite(KindUSB) {
		t.Error("offsite")
	}
	if a := advice(KindAzure); !strings.Contains(a, "SAS") || strings.Contains(a, "address") {
		t.Errorf("advice %q", a)
	}
	// Every error kind has Azure words that are not the generic fallback's or another storage's.
	generic := map[error]string{ErrAccess: "", ErrUnreachable: "", ErrNoSpace: ""}
	for err := range generic {
		got := PlainFor(KindAzure, err)
		if got == PlainFor("", err) && err != ErrNoSpace {
			t.Errorf("%v: Azure falls through to the neutral words: %q", err, got)
		}
		for _, not := range []string{"bucket", "access key id", "secret key"} {
			if strings.Contains(strings.ToLower(got), not) {
				t.Errorf("%v: %q has %q", err, got, not)
			}
		}
	}
	// Every Azure error wraps the general kind, so a caller that only knows ErrAccess or ErrUnreachable still copes.
	for _, e := range []error{classify(&hostexec.ExitError{Code: 1, Stderr: "ERROR CODE: AuthorizationPermissionMismatch"}, hostexec.Result{}),
		classify(&hostexec.ExitError{Code: 1, Stderr: "container.Create: PUT ... ERROR CODE: AuthorizationPermissionMismatch"}, hostexec.Result{})} {
		if !errors.Is(e, ErrAccess) {
			t.Errorf("%v does not wrap ErrAccess", e)
		}
	}
	if e := classify(&hostexec.ExitError{Code: 1, Stderr: `dial tcp: lookup a.blob.core.windows.net: no such host`}, hostexec.Result{}); !errors.Is(e, ErrUnreachable) || !errors.Is(e, ErrAzureAccount) {
		t.Errorf("unknown account: %v", e)
	}
	// A S3 host that does not exist is still just unreachable, never "Azure account".
	if e := classify(&hostexec.ExitError{Code: 1, Stderr: `dial tcp: lookup s3.example.org: no such host`}, hostexec.Result{}); errors.Is(e, ErrAzureAccount) {
		t.Error("S3 host taken for an Azure account")
	}
	// The migration lists the kind, and a repository on an unknown kind is refused, not treated as S3.
	h := newHarness(t)
	if _, err := h.svc.repoOf(context.Background(), "azur", c, Credentials{}, "x"); err == nil {
		t.Error("an unknown kind must be refused")
	}
	in := DestinationInput{Name: "x", Kind: "azure2", Config: c}
	if err := in.validate(true); err == nil || !strings.Contains(err.Error(), "azure") {
		t.Errorf("kind list: %v", err)
	}
}

func TestAzureUpdateKeepsOrReplacesTheCredential(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	d, err := h.svc.CreateDestination(ctx, "t", azInput())
	if err != nil {
		t.Fatal(err)
	}
	if d.Config.Auth != AzureAuthKey {
		t.Fatalf("auth %q", d.Config.Auth)
	}
	// No credential in the request: the stored key stays, and so does the word for it.
	h.fr.Seed("azure:yard-backup:/other", h.svc.DerivedPassword())
	d2, err := h.svc.UpdateDestination(ctx, "t", d.ID, azInput(func(in *DestinationInput) { in.Credentials = Credentials{}; in.Config.Folder = "other" }))
	if err != nil {
		t.Fatal(err)
	}
	if d2.Config.Auth != AzureAuthKey || d2.Config.Folder != "other" {
		t.Errorf("update %+v", d2.Config)
	}
	// The probe of that update ran with the stored key.
	last := h.local.Calls()[len(h.local.Calls())-1]
	if !slices.Contains(last.Env, "AZURE_ACCOUNT_KEY="+azKey) {
		t.Errorf("env %v", last.Env)
	}
	// A new SAS token replaces the key: the key is gone from the sealed secrets.
	if _, err := h.svc.UpdateDestination(ctx, "t", d.ID, azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS}; in.Config.Folder = "other" })); err != nil {
		t.Fatal(err)
	}
	rec, _ := h.app.FindRecordById(ColDestinations, d.ID)
	plain, err := h.box.Open(rec.GetString("secrets"))
	if err != nil {
		t.Fatal(err)
	}
	var stored Credentials
	if err := json.Unmarshal([]byte(plain), &stored); err != nil || stored != (Credentials{SasToken: azSAS}) {
		t.Errorf("secrets %q %v", plain, err)
	}
	var cfg DestConfig
	_ = rec.UnmarshalJSONField("config", &cfg)
	if cfg.Auth != AzureAuthSAS {
		t.Errorf("auth %q", cfg.Auth)
	}
}

func TestAzureSASThatCannotWriteIsRefusedOnSave(t *testing.T) {
	h := newHarness(t)
	h.fr.Seed("azure:yard-backup:/home", h.svc.DerivedPassword())
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		if sub == "snapshots" { // the write probe: a read-only token cannot take the lock
			return &hostexec.Answer{ExitCode: 1, Stderr: stderrOf(t, "sas-read-only.txt")}
		}
		return nil
	}
	_, err := h.svc.CreateDestination(context.Background(), "t", azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} }))
	if !errors.Is(err, ErrAzurePermission) {
		t.Fatalf("%v", err)
	}
	if n, _ := h.app.CountRecords(ColDestinations, nil); n != 0 {
		t.Error("a destination that cannot be written to was stored")
	}
	// The same repository with a token that can write opens, and is not initialised again.
	h.fr.Fail = nil
	if _, err := h.svc.CreateDestination(context.Background(), "t", azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} })); err != nil {
		t.Fatal(err)
	}
	if len(h.resticCalls("init")) != 2 { // one per attempt: init first, "already initialized" tells it is there
		t.Errorf("init calls %d", len(h.resticCalls("init")))
	}
}

func TestAzureExistingRepositoryWithAnotherPasswordIsNotTouched(t *testing.T) {
	h := newHarness(t)
	h.fr.Seed("azure:yard-backup:/home", "someone-elses")
	_, err := h.svc.CreateDestination(context.Background(), "t", azInput())
	if !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := h.svc.CreateDestination(context.Background(), "t", azInput(func(in *DestinationInput) { in.RepoPassword = "someone-elses" })); err != nil {
		t.Fatal(err)
	}
	// A container that cannot be created says so and stores nothing.
	h2 := newHarness(t)
	h2.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		return &hostexec.Answer{ExitCode: 1, Stderr: stderrOf(t, "sas-cannot-create-container.txt")}
	}
	_, err = h2.svc.CreateDestination(context.Background(), "t", azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} }))
	if !errors.Is(err, ErrAzureContainer) || !strings.Contains(Plain(err), "Create the container") {
		t.Errorf("container: %v", err)
	}
}

func TestAzureAPINeverReturnsTheKeyOrTheToken(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	body := `{"name":"Azure","kind":"azure","config":{"account":"myhomebackup","container":"yard-backup","folder":"home"},"credentials":{"accountKey":"` + azKey + `"}}`
	res := h.call("POST", "/api/yard/backups/destinations", admin, body)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	var d Destination
	decode(t, res.Body.Bytes(), &d)
	for _, text := range []string{res.Body.String(), h.call("GET", "/api/yard/backups/destinations", admin, "").Body.String(), h.call("GET", "/api/yard/backups", admin, "").Body.String()} {
		if strings.Contains(text, azKey) || strings.Contains(text, "accountKey") || strings.Contains(text, "sasToken") {
			t.Errorf("credentials leaked: %s", text)
		}
	}
	if !strings.Contains(res.Body.String(), `"hasCredentials":true`) || !strings.Contains(res.Body.String(), `"auth":"key"`) {
		t.Errorf("view %s", res.Body)
	}
	// Strict checks answer 400 with a sentence.
	for _, bad := range []string{
		`{"name":"x","kind":"azure","config":{"account":"My Account","container":"yard-backup"},"credentials":{"accountKey":"` + azKey + `"}}`,
		`{"name":"x","kind":"azure","config":{"account":"myhomebackup","container":"yard-backup","folder":"../x"},"credentials":{"accountKey":"` + azKey + `"}}`,
		`{"name":"x","kind":"azure","config":{"account":"myhomebackup","container":"yard-backup"},"credentials":{"accountKey":"` + azKey + `","sasToken":"` + azSAS + `"}}`,
	} {
		if r := h.call("POST", "/api/yard/backups/destinations", admin, bad); r.Code != http.StatusBadRequest || strings.Contains(r.Body.String(), azKey) {
			t.Errorf("%s = %d %s", bad, r.Code, r.Body)
		}
	}
	// A refused key is a sentence that holds no secret.
	h.fr.Fail = func(hostexec.Cmd, string) *hostexec.Answer {
		return &hostexec.Answer{ExitCode: 1, Stderr: stderrOf(t, "wrong-key.txt")}
	}
	r := h.call("POST", "/api/yard/backups/destinations", admin, strings.Replace(body, `"name":"Azure"`, `"name":"Azure two"`, 1))
	if r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), "Azure did not accept") || strings.Contains(r.Body.String(), azKey) {
		t.Errorf("wrong key = %d %s", r.Code, r.Body)
	}
	h.fr.Fail = nil
	if r := h.call("POST", "/api/yard/backups/destinations/"+d.ID+"/test", admin, ""); r.Code >= 300 {
		t.Errorf("test = %d %s", r.Code, r.Body)
	}
	if len(h.resticCalls("snapshots")) == 0 {
		t.Error("the test of an Azure destination must prove it can write")
	}
}

func TestAzureRecoveryKeyCountsItAndRecoverOpensTheRepository(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.CreateDestination(context.Background(), "t", azInput()); err != nil {
		t.Fatal(err)
	}
	if n := h.svc.RecoveryKey().CloudDestinations; n != 1 {
		t.Errorf("cloud destinations %d", n)
	}
	// "A new box": the repository exists at the Azure location with the password the recovery key gives; only the
	// recovery key and the connection details are known.
	h.fr.Seed("azure:yard-backup:/home", h.box.Derive("restic-repository"),
		SeedSnapshot(time.Now().Add(-time.Hour), 6<<20, []string{"yard", "settings"}, "/srv/yard/settings"))
	in := RecoverInput{RecoveryKey: h.box.RecoveryKey(), Destination: azInput(func(in *DestinationInput) { in.Credentials = Credentials{SasToken: azSAS} })}
	pts, err := h.svc.RecoverList(context.Background(), in)
	if err != nil || len(pts) != 1 || pts[0].Source != "settings" {
		t.Fatalf("%v %+v", err, pts)
	}
	last := h.local.Calls()[len(h.local.Calls())-1]
	if !slices.Contains(last.Env, "AZURE_ACCOUNT_SAS="+azSAS) || !slices.Contains(last.Args, "azure:yard-backup:/home") {
		t.Errorf("recover: %v %v", last.Args, last.Env)
	}
	// A hostile account name is refused before anything runs.
	bad := in
	bad.Destination = azInput(func(in *DestinationInput) { in.Config.Account = "x;rm" })
	var inv *Invalid
	if _, err := h.svc.RecoverList(context.Background(), bad); !errors.As(err, &inv) {
		t.Errorf("hostile recover: %v", err)
	}
}
