// @file main.go
// @description Conformance check of a suite app against docs/api/suite-accounts.md: `make suite-check APP=drift URL=http://127.0.0.1:8090 SECRET=<64 hex> YARD_URL=https://box.local`. It exercises the push routes (401 without or with a wrong key, roles, people, PUT, enabled:false, DELETE), the optional PUT /api/suite/config of the gate (404 is fine; when present it checks the key and the body, then clears it) and POST /api/suite/signin with a good token and every negative case (wrong alg including none, wrong aud or iss, expired, iat in the future, no iat, exp more than ten minutes ahead, a bad sub, replayed jti, wrong nonce, wrong key, a disabled person: 403). With STANDALONE=1 it expects every route to answer 404. It makes one throw-away person (suite-check-…@example.invalid) and removes it again; it never links an owner. Run it only against a test copy of an app: the person it makes is real for a moment.
// Used by: `make suite-check`; the unit test in this directory runs it against a minimal conformant fake.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jessevl/frameer/go/suitetoken"
	"github.com/jessevl/frameer/go/suitetoken/suitetokentest"
)

// Config is what the command needs.
type Config struct {
	App, URL, Secret, YardURL string
	Standalone                bool
	RateWait                  time.Duration // 0: 61 s
}

type checker struct {
	cfg      Config
	out      io.Writer
	client   *http.Client
	pushKey  string
	signKey  []byte
	failures int
}

func main() {
	var cfg Config
	flag.StringVar(&cfg.App, "app", os.Getenv("APP"), "the app's id: drift, harbour, lighthouse or reel")
	flag.StringVar(&cfg.URL, "url", os.Getenv("URL"), "the app's address, e.g. http://127.0.0.1:8090")
	flag.StringVar(&cfg.Secret, "secret", os.Getenv("SECRET"), "the app's <APP>_SUITE_SECRET (64 hex characters)")
	flag.StringVar(&cfg.YardURL, "yard-url", os.Getenv("YARD_URL"), "the app's <APP>_YARD_URL")
	flag.BoolVar(&cfg.Standalone, "standalone", os.Getenv("STANDALONE") == "1", "expect a standalone app: every route answers 404")
	flag.Parse()
	if cfg.App == "" || cfg.URL == "" || cfg.Secret == "" || (cfg.YardURL == "" && !cfg.Standalone) {
		fmt.Fprintln(os.Stderr, "usage: suite-check -app drift -url http://127.0.0.1:8090 -secret <hex> -yard-url https://box.local [-standalone]")
		os.Exit(2)
	}
	if run(cfg, os.Stdout) > 0 {
		os.Exit(1)
	}
}

// run executes every check and returns the number that failed.
func run(cfg Config, out io.Writer) int {
	c := &checker{cfg: cfg, out: out, client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	keys, err := suitetoken.Derive(cfg.Secret)
	if err != nil {
		fmt.Fprintln(out, "FAIL the secret:", err)
		return 1
	}
	c.pushKey, c.signKey = keys.Push, keys.Signin
	if cfg.Standalone {
		c.standalone()
	} else {
		c.push()
		c.config()
		c.signin()
	}
	if c.failures == 0 {
		fmt.Fprintln(out, "ok: the app conforms")
	}
	return c.failures
}

func (c *checker) fail(name, format string, args ...any) {
	c.failures++
	fmt.Fprintf(c.out, "FAIL %s: %s\n", name, fmt.Sprintf(format, args...))
}

func (c *checker) pass(name string) { fmt.Fprintf(c.out, "ok   %s\n", name) }

// do sends a request; auth is the full Authorization header ("" sends none).
func (c *checker) do(method, path, auth string, body any) (int, []byte) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.cfg.URL, "/")+path, rd)
	if err != nil {
		return 0, nil
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, raw
}

func (c *checker) expect(name string, want, got int, raw []byte) bool {
	if want != got {
		c.fail(name, "answered %d, want %d (%s)", got, want, strings.TrimSpace(string(raw[:min(len(raw), 120)])))
		return false
	}
	c.pass(name)
	return true
}

func (c *checker) standalone() {
	for _, r := range []struct{ m, p string }{{"GET", "/api/suite/roles"}, {"GET", "/api/suite/people"}, {"GET", "/api/suite/dbadmin"}, {"PUT", "/api/suite/dbadmin"}, {"DELETE", "/api/suite/dbadmin"}, {"PUT", "/api/suite/people/x"}, {"DELETE", "/api/suite/people/x"}, {"PUT", "/api/suite/config"}} {
		st, raw := c.do(r.m, r.p, "Suite "+c.pushKey, map[string]any{})
		c.expect("standalone "+r.m+" "+r.p, 404, st, raw)
	}
	st, raw := c.do("POST", "/api/suite/signin", "", map[string]any{"idToken": "a.b.c", "nonce": "n"})
	c.expect("standalone POST /api/suite/signin", 404, st, raw)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *checker) push() {
	suite := "Suite " + c.pushKey
	for _, a := range []struct{ name, auth string }{{"no authorization", ""}, {"wrong key", "Suite " + strings.Repeat("0", 64)}, {"wrong scheme", "Bearer " + c.pushKey}} {
		st, raw := c.do("GET", "/api/suite/roles", a.auth, nil)
		c.expect("roles with "+a.name+" is 401", 401, st, raw)
	}
	st, raw := c.do("GET", "/api/suite/roles", suite, nil)
	if c.expect("GET roles", 200, st, raw) {
		var r struct{ Roles map[string]string }
		if json.Unmarshal(raw, &r) != nil || r.Roles["admin"] == "" || r.Roles["member"] == "" {
			c.fail("GET roles", "needs a description for admin and member: %s", raw)
		}
		for k, v := range r.Roles {
			if len([]rune(v)) > 80 {
				c.fail("GET roles", "the description of %s is longer than 80 characters", k)
			}
		}
	}
	st, raw = c.do("GET", "/api/suite/people", suite, nil)
	ownerEmail := ownerEmailOf(raw)
	if c.expect("GET people", 200, st, raw) && !strings.Contains(string(raw), `"role":"owner"`) {
		// Under Yard the setup claim makes the owner before any push. A bare test instance has none, so the check
		// makes one, as Yard's first push would link it; an app with an owner (linked or not) is left alone.
		owner := map[string]any{"name": "Suite Check Owner", "email": "suite-check-owner@example.invalid", "role": "owner", "enabled": true}
		st, raw = c.do("PUT", "/api/suite/people/suite-check-owner", suite, owner)
		c.expect("PUT makes the owner on an app without one", 200, st, raw)
		ownerEmail = owner["email"].(string)
	}

	sub := "suite-check-" + randHex(6)
	defer func() { c.do("DELETE", "/api/suite/people/"+sub+"?data=delete", suite, nil) }()
	person := map[string]any{"name": "Suite Check", "email": sub + "@example.invalid", "role": "member", "enabled": true}
	st, raw = c.do("PUT", "/api/suite/people/"+sub, suite, person)
	c.expect("PUT creates a person", 200, st, raw)
	st, raw = c.do("PUT", "/api/suite/people/"+sub, suite, person)
	c.expect("PUT again updates the same person", 200, st, raw)
	bad := map[string]any{"name": "Suite Check", "email": sub + "@example.invalid", "role": "superuser", "enabled": true}
	st, raw = c.do("PUT", "/api/suite/people/"+sub, suite, bad)
	c.expect("PUT with an unknown role is 400", 400, st, raw)
	bad = map[string]any{"name": "Suite Check", "email": "not an address", "role": "member", "enabled": true}
	st, raw = c.do("PUT", "/api/suite/people/"+sub, suite, bad)
	c.expect("PUT with a bad e-mail is 400", 400, st, raw)
	c.passwordRefused(ownerEmail, sub+"@example.invalid")
	c.dbadmin()
	st, raw = c.do("GET", "/api/suite/people", suite, nil)
	if c.expect("GET people lists the person", 200, st, raw) && !strings.Contains(string(raw), sub) {
		c.fail("GET people lists the person", "%s is not in the answer", sub)
	}
	person["enabled"] = false
	st, raw = c.do("PUT", "/api/suite/people/"+sub, suite, person)
	c.expect("PUT enabled:false", 200, st, raw)
	st, raw = c.do("DELETE", "/api/suite/people/"+sub+"?data=keep", suite, nil)
	if st != 200 && st != 204 {
		c.fail("DELETE keep", "answered %d, want 200 or 204", st)
	} else {
		c.pass("DELETE keep")
	}
	st, raw = c.do("DELETE", "/api/suite/people/"+sub+"?data=keep", suite, nil)
	c.expect("DELETE of an unknown sub is 204", 204, st, raw)
}

// ownerEmailOf reads the owner's e-mail from a GET /api/suite/people answer ("" when there is none).
func ownerEmailOf(raw []byte) string {
	var out struct {
		People []struct{ Role, Email string } `json:"people"`
	}
	if json.Unmarshal(raw, &out) == nil {
		for _, p := range out.People {
			if p.Role == "owner" {
				return p.Email
			}
		}
	}
	return ""
}

// passwordRefused checks that a managed app has no password sign-in for anyone, the owner included: it answers
// 403 whatever the identity and from whatever address, even with a wrong password.
func (c *checker) passwordRefused(ownerEmail, memberEmail string) {
	for _, who := range []struct{ name, email string }{{"the owner", ownerEmail}, {"a member", memberEmail}} {
		if who.email == "" {
			continue
		}
		st, raw := c.do("POST", "/api/collections/users/auth-with-password", "", map[string]any{"identity": who.email, "password": "suite-check-not-the-password"})
		c.expect("password sign-in is refused for "+who.name+" (403)", 403, st, raw)
	}
}

// dbadmin checks the database admin routes: the key, the password rule, create, replace, report and remove.
func (c *checker) dbadmin() {
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		for _, a := range []struct{ name, auth string }{{"no authorization", ""}, {"wrong key", "Suite " + strings.Repeat("0", 64)}} {
			st, raw := c.do(m, "/api/suite/dbadmin", a.auth, map[string]any{"password": "suite-check-" + randHex(8)})
			c.expect(m+" dbadmin with "+a.name+" is 401", 401, st, raw)
		}
	}
	suite := "Suite " + c.pushKey
	defer func() { c.do("DELETE", "/api/suite/dbadmin", suite, nil) }()
	st, raw := c.do("PUT", "/api/suite/dbadmin", suite, map[string]any{"password": "short"})
	c.expect("PUT dbadmin with a short password is 400", 400, st, raw)
	st, raw = c.do("PUT", "/api/suite/dbadmin", suite, map[string]any{"password": "suite-check-" + randHex(12)})
	var made struct{ Email string }
	if c.expect("PUT dbadmin creates the superuser", 200, st, raw) && (json.Unmarshal(raw, &made) != nil || !strings.Contains(made.Email, "@")) {
		c.fail("PUT dbadmin creates the superuser", "answers no e-mail: %s", raw)
	}
	st, raw = c.do("PUT", "/api/suite/dbadmin", suite, map[string]any{"password": "suite-check-" + randHex(12)})
	c.expect("PUT dbadmin again sets a new password", 200, st, raw)
	st, raw = c.do("GET", "/api/suite/dbadmin", suite, nil)
	var got struct {
		Enabled bool
		Email   string
	}
	if c.expect("GET dbadmin", 200, st, raw) && (json.Unmarshal(raw, &got) != nil || !got.Enabled || got.Email != made.Email) {
		c.fail("GET dbadmin", "want enabled with the same e-mail: %s", raw)
	}
	st, raw = c.do("DELETE", "/api/suite/dbadmin", suite, nil)
	c.expect("DELETE dbadmin removes the superuser", 204, st, raw)
	st, raw = c.do("GET", "/api/suite/dbadmin", suite, nil)
	if c.expect("GET dbadmin after DELETE", 200, st, raw) && (json.Unmarshal(raw, &got) != nil || got.Enabled) {
		c.fail("GET dbadmin after DELETE", "still enabled: %s", raw)
	}
	st, raw = c.do("DELETE", "/api/suite/dbadmin", suite, nil)
	c.expect("DELETE dbadmin twice is 204", 204, st, raw)
}

// config checks the optional PUT /api/suite/config of the gate: the app is told its public names and the sign-in
// address, and an empty body clears them. An app that answers 404 predates it, which is allowed: Yard then treats the app
// as not supporting public sign-in. When the route is there it must check the push key and the body.
func (c *checker) config() {
	suite := "Suite " + c.pushKey
	st, raw := c.do("PUT", "/api/suite/config", "", map[string]any{"publicOrigins": []string{}, "signinUrl": ""})
	if st == 404 {
		c.pass("PUT /api/suite/config is optional: 404 means the app does not support public sign-in")
		return
	}
	c.expect("config without authorization is 401", 401, st, raw)
	st, raw = c.do("PUT", "/api/suite/config", "Suite "+strings.Repeat("0", 64), map[string]any{"publicOrigins": []string{}, "signinUrl": ""})
	c.expect("config with a wrong key is 401", 401, st, raw)
	// Whatever happens below, the app ends without public names.
	defer func() {
		st, raw := c.do("PUT", "/api/suite/config", suite, map[string]any{"publicOrigins": []string{}, "signinUrl": ""})
		if st != 200 && st != 204 {
			c.fail("PUT config with empty values clears them", "answered %d, want 200 or 204 (%s)", st, strings.TrimSpace(string(raw[:min(len(raw), 120)])))
		} else {
			c.pass("PUT config with empty values clears them")
		}
	}()
	good := map[string]any{"publicOrigins": []string{"https://suite-check.example.invalid"}, "signinUrl": "https://signin.example.invalid"}
	st, raw = c.do("PUT", "/api/suite/config", suite, good)
	if st != 200 && st != 204 {
		c.fail("PUT config", "answered %d, want 200 or 204 (%s)", st, strings.TrimSpace(string(raw[:min(len(raw), 120)])))
	} else {
		c.pass("PUT config")
	}
	// homeNets is optional: an app released before it answers 400, which is allowed. When it takes the field, a
	// GET (also optional) must return what was put.
	nets := map[string]any{"publicOrigins": []string{}, "signinUrl": "", "homeNets": []string{"2a02:1:1234:5600::/64"}}
	if st, raw = c.do("PUT", "/api/suite/config", suite, nets); st == 400 {
		c.pass("PUT config with homeNets: 400 means the app predates the field")
	} else if st != 200 && st != 204 {
		c.fail("PUT config with homeNets", "answered %d, want 200 or 204 (%s)", st, strings.TrimSpace(string(raw[:min(len(raw), 120)])))
	} else {
		c.pass("PUT config with homeNets")
		if gst, graw := c.do("GET", "/api/suite/config", suite, nil); gst == 200 {
			if strings.Contains(string(graw), "2a02:1:1234:5600::/64") {
				c.pass("GET config returns homeNets")
			} else {
				c.fail("GET config returns homeNets", "body %s", strings.TrimSpace(string(graw[:min(len(graw), 160)])))
			}
		} else {
			c.pass("GET /api/suite/config is optional")
		}
	}
	for name, bad := range map[string]map[string]any{
		"an origin that is not https":    {"publicOrigins": []string{"http://suite-check.example.invalid"}, "signinUrl": "https://signin.example.invalid"},
		"publicOrigins that is no list":  {"publicOrigins": "https://suite-check.example.invalid", "signinUrl": "https://signin.example.invalid"},
		"a sign-in address that is junk": {"publicOrigins": []string{"https://suite-check.example.invalid"}, "signinUrl": "javascript:alert(1)"},
	} {
		st, raw = c.do("PUT", "/api/suite/config", suite, bad)
		c.expect("config with "+name+" is 400", 400, st, raw)
	}
}

// lifetime is exp - iat of the tokens the check makes, Yard's own.
const lifetime = int64(suitetoken.Lifetime / time.Second)

// token is a sign-in token as the person with sub would carry it; mod changes the claims.
func (c *checker) token(sub, nonce string, mod func(*suitetoken.Claims)) string {
	t, _ := suitetoken.Sign(c.claims(sub, nonce, mod), c.signKey)
	return t
}

// signinWith posts a sign-in. Apps rate-limit sign-in like their password sign-in (the contract asks for it), and the
// negative cases below are a burst of failures, so a 429 waits for the window to pass and tries again.
func (c *checker) signinWith(token, nonce string) (int, []byte) {
	for try := 0; ; try++ {
		st, raw := c.do("POST", "/api/suite/signin", "", map[string]any{"idToken": token, "nonce": nonce})
		if st != http.StatusTooManyRequests || try >= 3 {
			return st, raw
		}
		fmt.Fprintf(c.out, "wait rate limited, trying again in %s\n", c.rateWait())
		time.Sleep(c.rateWait())
	}
}

// rateWait is how long a 429 waits: a minute and a bit, the usual sign-in window (tests set it short).
func (c *checker) rateWait() time.Duration {
	if c.cfg.RateWait > 0 {
		return c.cfg.RateWait
	}
	return 61 * time.Second
}

func (c *checker) signin() {
	sub := "suite-check-" + randHex(6)
	pushAuth := "Suite " + c.pushKey
	defer func() { c.do("DELETE", "/api/suite/people/"+sub+"?data=delete", pushAuth, nil) }()
	nonce := randHex(8)
	st, raw := c.signinWith(c.token(sub, nonce, nil), nonce)
	c.expect("sign-in with a good token", 200, st, raw)

	// Each bad token is otherwise valid, so a 401 can only be about the one thing wrong.
	otherKeys, _ := suitetoken.Derive(strings.Repeat("ab", 32))
	other := otherKeys.Signin
	negative := []struct {
		name string
		tok  func() string
	}{
		{"alg none", func() string {
			h := map[string]string{"alg": "none", "typ": "JWT"}
			p, _ := json.Marshal(c.claims(sub, nonce, nil))
			hb, _ := json.Marshal(h)
			return b64url(hb) + "." + b64url(p) + "."
		}},
		{"alg HS384", func() string {
			t, _ := suitetokentest.SignWithHeader(map[string]string{"alg": "HS384", "typ": "JWT"}, c.claims(sub, nonce, nil), c.signKey)
			return t
		}},
		{"alg RS256 header", func() string {
			t, _ := suitetokentest.SignWithHeader(map[string]string{"alg": "RS256", "typ": "JWT"}, c.claims(sub, nonce, nil), c.signKey)
			return t
		}},
		{"wrong aud", func() string { return c.token(sub, nonce, func(cl *suitetoken.Claims) { cl.Aud = "someone-else" }) }},
		{"wrong iss", func() string {
			return c.token(sub, nonce, func(cl *suitetoken.Claims) { cl.Iss = "https://evil.example" })
		}},
		{"expired", func() string {
			return c.token(sub, nonce, func(cl *suitetoken.Claims) { cl.Iat -= 600; cl.Exp = cl.Iat + lifetime })
		}},
		{"iat in the future", func() string {
			return c.token(sub, nonce, func(cl *suitetoken.Claims) { cl.Iat += 900; cl.Exp = cl.Iat + lifetime })
		}},
		{"wrong nonce", func() string { return c.token(sub, "another-nonce", nil) }},
		{"wrong key", func() string {
			t, _ := suitetoken.Sign(c.claims(sub, nonce, nil), other)
			return t
		}},
		// suitetoken.Sign refuses claims no verifier accepts, so these three are signed with any header.
		{"no iat", func() string {
			cl := c.claims(sub, nonce, nil)
			cl.Iat = 0
			t, _ := suitetokentest.SignWithHeader(map[string]string{"alg": "HS256", "typ": "JWT"}, cl, c.signKey)
			return t
		}},
		{"exp 30 minutes ahead", func() string {
			cl := c.claims(sub, nonce, nil)
			cl.Exp = cl.Iat + 30*60
			t, _ := suitetokentest.SignWithHeader(map[string]string{"alg": "HS256", "typ": "JWT"}, cl, c.signKey)
			return t
		}},
		{"a bad sub", func() string {
			cl := c.claims("not a valid sub!", nonce, nil)
			t, _ := suitetokentest.SignWithHeader(map[string]string{"alg": "HS256", "typ": "JWT"}, cl, c.signKey)
			return t
		}},
		{"the push key used as sign-in key", func() string {
			k, _ := hex.DecodeString(c.pushKey)
			t, _ := suitetoken.Sign(c.claims(sub, nonce, nil), k)
			return t
		}},
	}
	for _, n := range negative {
		st, raw := c.signinWith(n.tok(), nonce)
		c.expect("sign-in with "+n.name+" is 401", 401, st, raw)
	}
	replay := c.token(sub, nonce, nil)
	st, raw = c.signinWith(replay, nonce)
	c.expect("sign-in with a fresh jti", 200, st, raw)
	st, raw = c.signinWith(replay, nonce)
	c.expect("a replayed jti is 401", 401, st, raw)
	st, raw = c.signinWith("not a token", nonce)
	c.expect("a malformed token is 400 or 401", pick(st, 400, 401), st, raw)
	st, raw = c.do("POST", "/api/suite/signin", "", map[string]any{})
	c.expect("a body without a token is 400", 400, st, raw)

	// A disabled person is refused after a valid token.
	person := map[string]any{"name": "Suite Check", "email": sub + "@example.invalid", "role": "member", "enabled": false}
	st, raw = c.do("PUT", "/api/suite/people/"+sub, pushAuth, person)
	if c.expect("PUT enabled:false before the disabled sign-in", 200, st, raw) {
		n2 := randHex(8)
		st, raw = c.signinWith(c.token(sub, n2, nil), n2)
		c.expect("a disabled person is 403", 403, st, raw)
	}
}

func (c *checker) claims(sub, nonce string, mod func(*suitetoken.Claims)) suitetoken.Claims {
	now := time.Now().Unix()
	cl := suitetoken.Claims{Iss: strings.TrimRight(c.cfg.YardURL, "/"), Aud: c.cfg.App, Sub: sub, Iat: now, Exp: now + lifetime, Nonce: nonce, Jti: randHex(16),
		Name: "Suite Check", Email: sub + "@example.invalid", Role: "member"}
	if mod != nil {
		mod(&cl)
	}
	return cl
}

// pick returns got when it is one of the allowed statuses (so expect passes), else the first.
func pick(got int, allowed ...int) int {
	for _, a := range allowed {
		if a == got {
			return got
		}
	}
	return allowed[0]
}
