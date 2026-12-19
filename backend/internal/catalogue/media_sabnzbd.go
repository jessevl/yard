// @file media_sabnzbd.go
// @description SABnzbd 5.1. Before the first start Yard writes sabnzbd.ini with only a [misc] section (the app fills in the rest): API key, folders, user, password (SABnzbd keeps it in plain text, so the file is 0600 and owned by yardshare) and a host whitelist of the names the app is reached by. The API takes the key as apikey= in the query or body, never a header. The gotcha: with no [categories] section the first set_config makes the default categories and loses the dir just sent, so Yard sets each category, reads it back, and sets again until the read-back is right.
// Used by: media.go (entries).
package catalogue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
)

// SABnzbdCategories are the categories Reel files its downloads under (settings sabnzbd.category_series and
// sabnzbd.category_films in Reel). Each one's folder is its own name, below SABnzbd's complete folder.
var SABnzbdCategories = []string{"reel-series", "reel-films"}

type sabnzbd struct {
	env MediaEnv
	// cats are the categories Configure makes.
	cats []string
}

func newSABnzbd(env MediaEnv) MediaRecipe { return sabnzbd{env: env, cats: SABnzbdCategories} }

// INIValue writes a value the way SABnzbd's ini reader reads it back: bare when it has nothing special, else quoted
// with the quote it does not contain. A password with both kinds of quote cannot be stored, and is refused.
func INIValue(v string) (string, error) {
	if !strings.ContainsAny(v, ",;#\"'= ") {
		return v, nil
	}
	switch {
	case !strings.Contains(v, `"`):
		return `"` + v + `"`, nil
	case !strings.Contains(v, `'`):
		return `'` + v + `'`, nil
	}
	return "", fmt.Errorf("SABnzbd cannot keep a password with both kinds of quote in it. Choose another.")
}

func (r sabnzbd) iniPath() string { return r.env.ConfigDir("sabnzbd") + "/sabnzbd.ini" }

func (r sabnzbd) Prepare(_ context.Context, inst Instance) error {
	if inst.User == "" || inst.Password == "" {
		return fmt.Errorf("SABnzbd needs the user name and password to write its first configuration")
	}
	key, err := r.env.Key("sabnzbd")
	if err != nil || key == "" {
		return fmt.Errorf("Yard has no API key for SABnzbd")
	}
	pw, err := INIValue(string(inst.Password))
	if err != nil {
		return err
	}
	nzb := make([]byte, 16)
	if _, err := rand.Read(nzb); err != nil {
		return fmt.Errorf("make a key: %w", err)
	}
	dir, err := ensureConfigDir(r.env, inst, "sabnzbd")
	if err != nil {
		return err
	}
	ini := strings.Join([]string{
		"__version__ = 19",
		"[misc]",
		"api_key = " + key,
		"nzb_key = " + hex.EncodeToString(nzb),
		"host = 0.0.0.0",
		"port = 8080",
		"host_whitelist = " + joinNames(", ", serverNames(r.env, "sabnzbd")) + ",",
		"download_dir = " + dataDir + "/usenet/incomplete",
		"complete_dir = " + dataDir + "/usenet/complete",
		"username = " + inst.User,
		"password = " + pw,
		"",
	}, "\n")
	if _, err := writeOnce(r.env, inst, dir+"/sabnzbd.ini", []byte(ini), 0o600); err != nil {
		return fmt.Errorf("write sabnzbd.ini: %w", err)
	}
	return nil
}

// Ready: mode=version is the one call that needs no key.
func (r sabnzbd) Ready(ctx context.Context, _ Instance) error {
	var out obj
	if err := r.env.api("sabnzbd", nil).getJSON(ctx, "/api?mode=version&output=json", &out); err != nil {
		return err
	}
	if str(out, "version") == "" {
		return fmt.Errorf("SABnzbd is not ready")
	}
	return nil
}

// sab runs a mode with the key and returns the decoded answer. The order of parameters is the one the app was recorded with.
func (r sabnzbd) sab(ctx context.Context, params ...string) (obj, error) {
	key, err := r.env.Key("sabnzbd")
	if err != nil || key == "" {
		return nil, fmt.Errorf("Yard has no API key for SABnzbd")
	}
	q := make([]string, 0, len(params)/2+2)
	for i := 0; i+1 < len(params); i += 2 {
		q = append(q, params[i]+"="+url.QueryEscape(params[i+1]))
	}
	q = append(q, "output=json", "apikey="+url.QueryEscape(key))
	var out obj
	err = r.env.api("sabnzbd", nil, key).getJSON(ctx, "/api?"+strings.Join(q, "&"), &out)
	return out, err
}

func (r sabnzbd) categories(ctx context.Context) (map[string]obj, error) {
	out, err := r.sab(ctx, "mode", "get_config", "section", "categories")
	if err != nil {
		return nil, err
	}
	cfg, _ := out["config"].(obj)
	list, _ := cfg["categories"].([]any)
	have := map[string]obj{}
	for _, c := range list {
		if o, ok := c.(obj); ok {
			have[str(o, "name")] = o
		}
	}
	return have, nil
}

// Configure makes Reel's categories, twice if it takes twice.
func (r sabnzbd) Configure(ctx context.Context, _ Instance) error {
	want := map[string]string{}
	for _, c := range r.cats {
		want[c] = c
	}
	for pass := 0; pass < 2; pass++ {
		have, err := r.categories(ctx)
		if err != nil {
			return fmt.Errorf("categories: %s", sentence(err))
		}
		for _, name := range r.cats {
			if cur, ok := have[name]; ok && str(cur, "dir") == want[name] {
				continue
			}
			if _, err := r.sab(ctx, "mode", "set_config", "section", "categories", "keyword", name, "name", name, "dir", want[name], "pp", "", "script", "Default", "priority", "-100"); err != nil {
				return fmt.Errorf("category %s: %s", name, sentence(err))
			}
		}
	}
	have, err := r.categories(ctx)
	if err != nil {
		return fmt.Errorf("categories: %s", sentence(err))
	}
	for name, dir := range want {
		if str(have[name], "dir") != dir {
			return fmt.Errorf("SABnzbd did not keep the folder of the %s category", name)
		}
	}
	return nil
}

// editINI stops the container, changes keys in [misc] and starts it again.
func (r sabnzbd) editINI(ctx context.Context, inst Instance, kv map[string]string) error {
	if err := r.env.Stop(ctx, "sabnzbd"); err != nil {
		return fmt.Errorf("stop SABnzbd: %w", err)
	}
	var werr error
	func() {
		b, err := r.env.Files.ReadFile(r.iniPath())
		if err != nil {
			werr = fmt.Errorf("read sabnzbd.ini: %w", err)
			return
		}
		text := string(b)
		for k, v := range kv {
			text = setINIKey(text, "misc", k, v, " = ")
		}
		owner, err := r.env.Owner()
		if err != nil {
			werr = err
			return
		}
		if err := r.env.Files.WriteFile(inst.Actor, r.iniPath(), []byte(text), 0o600, &owner); err != nil {
			werr = fmt.Errorf("write sabnzbd.ini: %w", err)
		}
	}()
	if err := r.env.Start(ctx, "sabnzbd"); err != nil {
		return fmt.Errorf("start SABnzbd: %w", err)
	}
	return werr
}

// ResetPassword rewrites the plain-text password in the ini with the app stopped.
func (r sabnzbd) ResetPassword(ctx context.Context, inst Instance, user, password string) error {
	pw, err := INIValue(password)
	if err != nil {
		return err
	}
	kv := map[string]string{"password": pw}
	if user != "" {
		kv["username"] = user
	}
	return r.editINI(ctx, inst, kv)
}

func (r sabnzbd) RotateKey(ctx context.Context, inst Instance, key string) error {
	return r.editINI(ctx, inst, map[string]string{"api_key": key})
}

// setINIKey sets key in section of an INI text, replacing the line or adding it at the top of the section, adding the
// section when it is missing. sep is " = " for SABnzbd.
func setINIKey(text, section, key, value, sep string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	header := "[" + section + "]"
	in, found := false, false
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if in && !found {
				out = append(out, key+sep+value)
				found = true
			}
			in = t == header
			out = append(out, l)
			continue
		}
		if in && !found {
			if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(k) == key {
				out = append(out, key+sep+value)
				found = true
				continue
			}
		}
		out = append(out, l)
	}
	if in && !found {
		out = append(out, key+sep+value)
		found = true
	}
	if !found {
		out = append(out, header, key+sep+value)
	}
	return strings.Join(out, "\n") + "\n"
}
