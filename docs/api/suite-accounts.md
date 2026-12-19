# Suite accounts: people in Yard, sign-in with Yard

The contract between Yard and every suite app (Drift, Harbour, Lighthouse, Reel) for accounts. How it looks to a person is in [sign-in.md](../sign-in.md).

## The model in one paragraph

An app runs **standalone** (its own accounts) or **managed by Yard**. It is managed when both `<APP>_YARD_URL` and `<APP>_SUITE_SECRET` are set; Yard sets them for an app it installs. Under Yard, a person is a Yard record (not a Linux user). Yard's People › Access matrix decides which apps each person may use and with which role. Yard **pushes** people and roles to each app on its published port (checked by the push key), and the browser **signs in with Yard** and comes back with a signed token. After that the app runs its own session. Roles are only **owner**, **admin** and **member**, in Yard and in every app. Kids are not people: Harbour keeps them as profiles that never sign in.

## Roles

| Role | Meaning |
|---|---|
| `owner` | The person who set up Yard (Yard's first admin). Exactly one. Fixed: never changed or removed through the matrix. In an app it is the existing owner (also the PocketBase superuser when standalone; under Yard the superuser is separate, see "Database admin"). |
| `admin` | The app's admin: its household or instance settings. Each app says in its own words what that means (`GET /api/suite/roles`). |
| `member` | Uses the app with their own data. |

No other role exists in any app's suite contract.

## Env (Yard fills both; compose takes them as `${NAME}` like the others)

| Name | Meaning |
|---|---|
| `<APP>_YARD_URL` | Yard's address for the browser, scheme and host, no trailing slash (`https://box.local`). The same address Yard puts first in `<APP>_SUITE_APPS`. |
| `<APP>_SUITE_SECRET` | 32 random bytes, hex (64 characters). Generated once at install, sealed in Yard's `apps` record and written to the app's `.env` (mode 600) like `<APP>_SETUP_TOKEN`. Never logged or returned by any API. |

Both set → managed. Like `<APP>_SUITE_APPS`, Yard adds the `${NAME}` compose lines itself (install, and installed apps by the sync job), and only while it knows its own address; the secret is made once and never replaced, `YARD_URL` follows the address. Either missing or empty → standalone (an app logs one line at start if only one is set and stays standalone). The client id is the app's id: `drift`, `harbour`, `lighthouse`, `reel`.

Two keys are derived from the secret, so neither use can be turned into the other:

- push key = `HMAC-SHA256(secret_bytes, "yard-suite-push-v1")`, hex
- sign-in key = `HMAC-SHA256(secret_bytes, "yard-suite-signin-v1")`, raw 32 bytes

`secret_bytes` is the hex-decoded secret.

## Push: Yard → app (push key; the proxy refuses these on public names)

Yard calls `http://127.0.0.1:<published port>` exactly as for the setup claim (same loopback-only dialer on Yard's side; the app sees the call from the Docker gateway, not from loopback, so it must rely on the push key and not on the address; the generated proxy config answers `404` for `/api/suite/people*`, `/api/suite/roles`, `/api/suite/dbadmin`, `/api/suite/config` and `/api/suite/restore/*` on every public suite name, while `/api/suite/info`, `/api/suite/signin` and the app list stay reachable; no redirects, no proxy, 10 s timeout, 4 KiB responses except `GET /api/suite/people`: 256 KiB). Every call carries `Authorization: Suite <push key hex>`; the app compares in constant time and answers `401` otherwise, `404` when it is standalone (the routes behave as if absent). The app unbinds PocketBase's reject-unknown-token check on these routes only (see the PocketBase 0.42 note in each app).

### `GET /api/suite/roles`

```json
{ "roles": { "admin": "Household, kids and the Home mailbox", "member": "Plans everything, reads their own mail" } }
```

Short descriptions in the app's own words, for the matrix popover. At most 80 characters each.

### `GET /api/suite/people`

```json
{ "people": [ { "sub": "k3j2…", "name": "Sanne", "email": "sanne@example.com", "role": "admin", "enabled": true } ] }
```

Every account the app has linked to a Yard person (`sub` set), plus, with `"sub": null`, accounts it has that are not linked (standalone leftovers; Yard shows them, and nothing else happens).

### `PUT /api/suite/people/{sub}`

```json
{ "name": "Sanne", "email": "sanne@example.com", "locale": "nl", "role": "admin", "enabled": true }
```

| Field | Rules |
|---|---|
| `sub` (path) | Yard's person id, 1 to 64 characters `[A-Za-z0-9_-]`. The only identity key. |
| `name` | 1 to 80 characters. |
| `email` | Valid, at most 254. Unique in the app. |
| `locale` | Optional BCP 47 tag; the app may ignore it. |
| `role` | `owner`, `admin` or `member`. |
| `enabled` | `false` = no access: the app ends the person's sessions and device passwords stop working, data stays. |

Upsert. The app finds the account by `sub`; when there is none and `role` is `owner`, it links its existing owner (the one the setup claim made) by setting `sub` on it, whatever its e-mail, and from then on Yard's name and e-mail win; otherwise it creates the account with no usable password. A pushed account never becomes the owner by being first: only `role: owner` makes one. A second `owner` with a different `sub` answers `409`. An `email` that another account already uses answers `409` with `data.email`. Answers `200` with the person as in `GET`.

### `DELETE /api/suite/people/{sub}?data=keep|delete`

Removes the account and answers `204`. `keep` (default): what the person made in shared places stays, with their name, and their own space goes to the owner as "<name> (kept)" where the app has one (Drift's Personal workspace); an app with nothing to hand over (Lighthouse, Reel: the person's own reading or watching state is all there is) treats `keep` like `delete` and says so in its roles text. `delete`: the app deletes the person's own data as its own account deletion does. The owner cannot be deleted (`409`). Before the app has an owner, `keep` answers `409` (there is nobody to hand things to). Unknown `sub`: `204`.

### Database admin: `GET`, `PUT`, `DELETE /api/suite/dbadmin`

Under Yard the app's PocketBase superuser is **not** the owner: it does not share the owner's e-mail or password, and it does not exist until the owner switches *Database admin* on in Yard. The e-mail is fixed, `dbadmin@<app>.yard.local` (`<app>` is the client id: `drift`, `harbour`, `lighthouse`, `reel`). Same `Authorization: Suite <push key>`, same dialer rules and the same `401`/`404` as the other push routes.

- `PUT {"password": "…"}` (8 characters to 71 bytes, else `400`) creates the superuser, or sets its password and ends its sessions. Answers `200 {"email": "dbadmin@<app>.yard.local"}`.
- `DELETE` removes it and answers `204` (also when there is none).
- `GET` answers `{"enabled": bool, "email": "dbadmin@<app>.yard.local"}`.

The superuser, superuser tokens and `/_/` stay home and Tailscale only. `<APP>_RESET_ADMIN_PASSWORD` is the from-the-host reset: under Yard it sets this superuser's password (creating it if needed) and nobody's app password. An app does not create or sync a superuser from the owner in managed mode. Yard stores only the on/off state, never the password (the switch is documented in [suite.md](suite.md)).

### `PUT /api/suite/config` (optional)

The gate's push. Body, with the same `Authorization: Suite <push key hex>`:

```json
{ "publicOrigins": ["https://files.example.net"], "signinUrl": "https://signin.example.net", "homeNets": ["2001:db8:1234:5600::/64"] }
```

- `publicOrigins`: the `https` origins (no path) on which the app is public through Yard's proxy; empty when it has none. `signinUrl`: the public sign-in name's origin; `""` when the gate is off or the app has no public name. An empty body state (`[]` and `""`) **clears** both. The app keeps them (in its database, not env) and, on a request whose `Host` is one of `publicOrigins`, answers `GET /api/suite/info` with `yardUrl` = `signinUrl`.
- `homeNets` (optional): the global IPv6 prefixes on-link on the box's LAN, which an app in a Docker bridge network cannot see. The app treats a client address inside one of them as home for its home-only checks (the database admin, `/_/`), as it does for private ranges. Each entry is an IPv6 prefix between `/48` and `/64` inside `2000::/3`; anything else is `400`. Yard always sends it, even with the gate off, as `[]` when there is none, and again whenever the prefixes change (it recomputes every minute). An app may offer `GET /api/suite/config` (same key) that returns the stored values; `make suite-check` compares it when present. An app that does not know the field answers `400`: Yard shows the config as pending and retries.
- `200` or `204`; `401` for a wrong key; `400` for an origin that is not `https` or a `signinUrl` that is not an `https` origin or empty.
- **Optional:** an app that answers `404` does not support it; Yard shows it as not supporting public sign-in and does not retry until the app is deployed again. Yard sends it with the people push's queue and retry, on every full reconcile (start, install, update, the 10-minute retry) and when the gate or a public route changes. `make suite-check` tests it when present.

### When Yard pushes

On every change in the matrix or to a person's name, e-mail or locale; on removing a person; after an app install or update has reached healthy (for a fresh install: after its setup claim made the owner; a full reconcile: `GET /api/suite/people`, then `PUT` every person with access and `PUT enabled:false` for linked people without); and once at Yard's start for every installed app. A failed push is retried by the next reconcile; Yard shows "Not sent yet" on the person until it lands.

## Sign-in: browser → Yard → app

OpenID Connect implicit flow with `response_type=id_token`, `response_mode=fragment`, signed with HS256 under the sign-in key. No back channel: the app never calls Yard, so a container needs no route to Yard.

1. **The app's sign-in page** (managed) shows *Continue with Yard*. It reads `GET /api/suite/info` (public, no auth):
   ```json
   { "managed": true, "yardUrl": "https://box.local", "clientId": "drift" }
   ```
   Standalone: `{ "managed": false }`. When Yard has told the app its public names (`PUT /api/suite/config`, below) and the request's `Host` is one of them, `yardUrl` is the sign-in URL instead (`https://signin.<domain>`): the app answers by the name the browser used. The app's own redirect URI is then its public origin.
2. **Start.** The frontend makes `state` and `nonce` (16 random bytes each, base64url), keeps them in `sessionStorage` with the path to return to, and goes to:
   ```
   <yardUrl>/authorize?client_id=drift&response_type=id_token&response_mode=fragment
     &redirect_uri=<the app's own origin>/suite/callback&scope=openid%20profile%20email
     &state=…&nonce=…
   ```
3. **Yard** (`/authorize` is a page of Yard's frontend, reachable from home and Tailscale only, see "The app in managed mode"): when nobody is signed in it shows Yard's sign-in and continues after it. Then it calls `POST /api/yard/oidc/authorize` with the query as JSON. Yard checks that `client_id` is an installed suite app, that `redirect_uri` is `<origin>/suite/callback` where `<origin>` is one of the addresses Yard routes to that app (its public URL, its `.local` name, and the plain-HTTP origin when that switch is on), that `response_type`, `response_mode` and `scope` are exactly as above, and that the signed-in person has access to that app. It answers `{ "redirect": "<redirect_uri>#id_token=…&state=…" }` and the page navigates there. No consent screen: suite apps are first-party. A person without access gets a Yard page: "You don't have Drift yet. Ask Jelle." with no redirect. A bad `client_id` or `redirect_uri` never redirects (Yard shows the error itself).
4. **The token** (JWT, header `{"alg":"HS256","typ":"JWT"}`):
   ```json
   { "iss": "https://box.local", "aud": "drift", "sub": "k3j2…", "iat": 1764670000, "exp": 1764670120,
     "nonce": "…", "jti": "…", "name": "Sanne", "email": "sanne@example.com", "role": "admin" }
   ```
   Yard signs it with Frameer's `go/suitetoken` (`NewClaims`, `Sign`), which the apps' verifier comes from too; a golden token in both repos pins these bytes. `exp` is `iat + 120`. `locale` is left out: Yard has no language per person (the claim is optional, like the field of the `PUT`). `jti` is 16 random bytes, base64url.
5. **The app's `/suite/callback`** page reads the fragment, clears it from the address bar (`history.replaceState`), checks `state` against `sessionStorage` (mismatch: "This sign-in link was not started here. Try again."), and posts:
   ```
   POST /api/suite/signin   { "idToken": "…", "nonce": "…" }
   ```
6. **The app's backend** verifies: alg exactly HS256 (reject anything else, `none` included), signature under the sign-in key (constant time), `iss` equals `<APP>_YARD_URL`, `aud` equals the app id, `exp` in the future and `iat` not more than 5 minutes ahead (clock skew), `nonce` equals the posted nonce, `jti` not seen in the last 10 minutes (kept in memory; a restart forgetting them is acceptable at a 120 s lifetime). Then it upserts the person from the token exactly as a `PUT` would (so a missed push heals at sign-in), refuses with `403` "You don't have access to Drift. Ask your Yard admin." when the stored account is disabled, and signs the person in with **the app's normal session**: same response shape as its password sign-in, same "keep me signed in" behaviour (default on), same session records. Errors: `400` malformed, `401` bad signature/expired/replayed/nonce, `403` disabled, `404` standalone. Rate-limited like the password sign-in. Frameer's `suitetoken.Verifier` makes these checks and a few stricter ones every token Yard issues meets: `iat` present and before `exp`, `exp` at most 10 minutes ahead and `exp - iat` at most 10 minutes (so a token never outlives the memory of its `jti`), strict base64url, `sub` matching `^[A-Za-z0-9_-]{1,64}$`, the signature checked before the claims are read.

## The app in managed mode

- **Sign-in page:** Frameer `ContinueWithYard` and nothing else: no e-mail and password form and no owner link. Every password sign-in path answers `403` "Sign in with Yard." (PocketBase's auth-with-password on `users`, any app-specific login route, an owner password change). Sign-up, "Ask for an invite" and invitation acceptance are off.
- **No password, no owner fallback:** nobody signs in with a password under Yard, the owner included; the app UI hides the password link and form. Trade-off: if Yard is down, nobody can start a new app session (a session already started keeps working until it ends). Recovery is from the host: `<APP>_RESET_ADMIN_PASSWORD` for the database admin, Yard's own recovery for Yard. The setup claim link, which makes the owner once, still starts the owner's first session, and under Yard it sets **no password**: the managed claim page (`GET /api/claim/{secret}` answers `managed: true`) shows the welcome and one "Open <App>" button, `POST /api/claim/{secret}/accept` takes an empty body and spends the link and starts the session, and a `password` sent anyway is ignored (not refused with 400); the owner keeps the random, unusable password the claim set. A standalone app's claim link still asks for a password.
- **No public Yard, except the gate:** Yard's `/authorize` page, like all of Yard, is reachable from home and Tailscale only. The one exception is the sign-in name the owner turns on ("The gate" below): there, and only there, people sign in from the internet (password and two-step, members too; that is Yard's password, never an app's) and Yard's `/authorize` and forward auth work. Without the gate, people away from home sign in over Tailscale or keep a session started at home.
- **Settings › People (or the app's equivalent):** Frameer `ManagedByYard` strip ("People are managed in Yard." with *Open in Yard ↗* to `<yardUrl>/people`). Names, e-mails and roles are read-only; *Add person* becomes *Add person in Yard ↗*. Everything the app owns stays editable (Drift workspaces, Harbour colours and kids, Reel TVs, Lighthouse feeds).
- **Settings › Account:** name, e-mail, password and two-step are locked rows with *Change in Yard ↗* (`<yardUrl>/account`), with no exception (the owner has no app password either). Device passwords (DAV, WebDAV) stay in the app.
- **Sign out** signs out of the app only.
- Nothing here changes standalone behaviour; every app keeps its standalone tests green.

## The gate

With Sign in from the internet on, a suite app may be public. Its public name sends the browser to `https://signin.<domain>/forward-auth?rd=…` (forward auth) or the app sends it to `/authorize` there (sign-in with Yard). On that name people sign in with password **and** a two-step code (members too; a person without two-step reads the same answer as for a wrong password, and the page says "Signing in from outside needs two-step. Set it up in Yard at home."). A session started there is gate-scoped: it can grant forward auth, authorize an app and pass verify, and nothing else. Yard accepts, as a `redirect_uri` origin, the public name of the app itself (a route with `public` on) and no other app's. Forward auth for a suite app's route lets a person through when the Access matrix gives them that app at any role, rechecked on every request; removing the tick locks them out on their next request. Key-checked paths (share links, sync, Cast) pass without Yard's sign-in only on a route with keyed doors on. Details: [network.md](network.md).

## Yard's side (summary; details in Yard's own docs)

- A person is a Yard record: name, e-mail (required, unique), Yard role (`admin` or `member`; the owner is the first admin), per-app role, per-share access. Linux is involved only when needed: the Files tick makes a hidden share account for Samba (no login, no home, reserved uid range, hidden like `yardshare`); the Linux login tick (admins only) makes a real login user with shell, SSH keys and optional sudo.
- Members sign in to Yard and see only Your account (name, e-mail, password, two-step), their apps and how to reach their shares.
- People › Access is the matrix; on a phone each person opens a panel with the same choices.

## Conformance

`make suite-check APP=drift URL=http://127.0.0.1:8090 SECRET=<64 hex> YARD_URL=https://box.local` (add `STANDALONE=1` for an app run without the two variables) runs `backend/cmd/suite-check` against a running copy of an app:

- password sign-in: refused with `403` for the owner and for a member (managed mode has none);
- the dbadmin routes: `401` without a key and with a wrong key, `400` for a short password, `PUT` creates and replaces, `GET` reports, `DELETE` removes (and `204` again);
- push routes: `401` without a key, with a wrong key and with the wrong scheme; roles (admin and member described, 80 characters at most); people; `PUT` creates and updates, `400` for an unknown role and a bad e-mail, `enabled:false`; `DELETE` and `204` for an unknown sub;
- sign-in: a good token (`200`); every negative case on an otherwise valid token (`alg: none`, HS384, an RS256 header, wrong `aud`, wrong `iss`, expired, `iat` 15 minutes ahead, wrong nonce, wrong key, the push key used as the sign-in key: `401`), a replayed `jti` (`401`), a malformed token, a disabled person (`403`);
- the optional `PUT /api/suite/config`: `404` is fine (the app does not support it); when present, `401` without a key and with a wrong key, `200` or `204` for a good body, `400` for an origin that is not `https`, `publicOrigins` that is not a list and a junk `signinUrl`, `homeNets` put and (when the app has a GET) read back (a `400` there means the app does not know it), and the empty body clears it (it is sent again at the end);
- standalone: every route answers `404` (the dbadmin routes included).

It makes one throw-away person (`suite-check-…@example.invalid`) and removes it; run it against a test copy. It never sends `role: owner`, so it cannot link an owner. The tokens come from Frameer's `suitetoken` (bad headers from `suitetokentest`), unit-tested against a conformant fake and four fakes that each break one rule. Each app also has its own tests for the same cases.

## Yard's endpoints (all JSON)

| Endpoint | Who | What |
|---|---|---|
| `POST /api/yard/oidc/authorize` | any signed-in person (`RequireUser`, only issues a token for the caller) | Body: the query of `/authorize` (`client_id`, `redirect_uri`, `response_type`, `response_mode`, `scope`, `state`, `nonce`). `200 {redirect}`; `400` with `data.kind` `client`, `redirect` or `request` (never a redirect); `403` `data.kind: "no-access"` with `data.app` and `data.owner` (the owner's name); `401` signed out. Audit `suite.signin` (person, app, role; never the token). |
| `GET /api/yard/access` | admin | `{apps:[{id,name,state,roles,unsupported,other}], people:[{id,owner,apps:{<id>:{role,state,message}}}]}`. `role` is `owner`, `admin`, `member` or `""`; `state` is `ok`, `pending` (not sent yet) or `unsupported` (the app does not speak the contract). An app outside the suite with at least one route that has Yard's sign-in is one more column with `other: true` and `roles {member: "Can open"}`: admins read `admin` (owner `owner`), a ticked member `member`, state always `ok`. The column goes with the app's last such route. |
| `PUT /api/yard/access/{person}` | admin | `{apps:{drift:"admin"|"member"|"none"}}`: saved at once, pushed in the background, audited as `suite.access`. `409` for the owner, `400` for an app that is not installed. For an app outside the suite only `member` and `none` are valid (`400` otherwise, and for an admin, who can always open it); nothing is pushed. Answers the person's row. |
| `POST /api/yard/people/{id}/remove` | admin | Also takes `apps: {drift:"keep"|"delete"}` (default keep) for what happens to the person's things in each installed app. |

The owner's `person_apps` rows (role `owner`) are made for every installed app and taken away with the app. Pushes are retried by every reconcile and by a loop every 10 minutes; an app that answers `404` is left alone until it is deployed again.

## End-to-end test (Yard fake host + a real Drift + Chromium)

`scripts/suite-e2e.sh` builds Yard as it ships (`serve-example.sh`), builds Drift from `DRIFT_REPO` (default `../drift`, beside this repository; its `frontend/dist` must be built) and runs `scripts/suite-e2e.mjs` (Playwright from `PLAYWRIGHT_FROM`, default `../harbour/frontend`). About four minutes; it needs a free `E2E_YARD_PORT` (7283) and `E2E_DRIFT_PORT` (8091), keeps its data in `E2E_WORK` (`~/.cache/e2e-suite`, removed at the end unless `E2E_KEEP=1`) and stops both processes by pid.

It runs: first-run setup; Drift installed from the suite list (the example box ships one, which is removed first) and claimed through the owner's claim link; a member added and ticked Drift = Member in People › Access (Drift lists the member through the push key, no "Not sent yet"); the member's Continue with Yard through Yard's `/authorize` back to Drift's `/suite/callback` (Personal and the household workspace, household role `member`); the click-to-ready time; No access ends the Drift session (401, sign-in page); Admin changes the household role; a member without Drift sees Yard's no-access page; the owner has no password sign-in on Drift (no form, `403`). Screenshots go to `E2E_SHOTS` (default `$E2E_WORK/shots`).

The browser reaches `https://drift.local` and `https://orchard.local` (the addresses Yard writes into the app) through Playwright route interception to the two loopback ports, ignoring certificate errors in the test browser only.

- **Never port 8090.** The catalog says Drift publishes 8090, where a real Drift may run on a developer machine. `YARD_SUITE_PORTS=drift=8091` makes Yard's claim and push client dial 8091 instead. It is read only when `YARD_HOST=fake`; the address stays 127.0.0.1.
- **Drift's budget:** Drift allows 5 sign-ins a minute per address (password, setup claim and Sign in with Yard share it); the test paces itself.
- **Not covered in fake mode:** containers (the compose file is written but nothing runs it; the test starts the Drift binary itself with the `.env` Yard wrote), Yard's reverse proxy and TLS (`drift.local` and `orchard.local` are mapped by the browser), mDNS names, and the real image pull. The first-run wizard is skipped through the API.
