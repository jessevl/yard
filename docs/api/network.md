# Network: routes, the proxy, local CA, Tailscale and forward auth

Routes give an app a name (`photos.local`) and decide who may reach it. Yard builds Caddy's
config from them and pushes it to `yard-proxy`. Code: `backend/internal/network` (routes, proxy, CA, forward auth),
`backend/internal/mdns` and `backend/internal/sysbus/avahi.go` (`.local` names), `backend/internal/remote` (Tailscale).

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Two
endpoints (`verify` and `callback` under Forward auth) are called by the proxy and a browser, not by the UI; they are
the only exceptions and are explained there.

## The route object

```json
{
  "id": "k3v9x0q2m1b7c4d",
  "host": "photos.local",
  "app": "immich",
  "target": "immich-server:2283",
  "home": true,
  "tailnet": false,
  "public": false,
  "forwardAuth": false,
  "homeHttp": false,
  "rateLimit": false,
  "checklist": { "appLogin": false, "adminBlocked": false },
  "problem": "",
  "publicChecklist": {
    "ready": false,
    "items": [
      { "id": "https", "label": "HTTPS only", "state": "yes", "detail": "…", "required": false },
      { "id": "appLogin", "label": "The app has its own login", "state": "no", "detail": "…", "required": true }
    ]
  }
}
```

| Field | Meaning |
|---|---|
| `host` | The DNS name the proxy answers, lower case. `<word>.local` (one label) or your own domain. `.ts.net` names and Yard's own name are refused. |
| `app` | The app's slug; empty for a route that belongs to no app. |
| `target` | Where it goes: `<container>:<port>`, or `host:<port>` for a service on the box itself. Routes to `yard` and `yard-*` containers are refused. |
| `home`, `tailnet`, `public` | The three ways in. At least one must be on. Each decides which client addresses the proxy serves for this route (see Access below). **With a home domain set** `home` and `tailnet` do not matter for the names under it: every `<prefix>.<domain>` name answers at home and on the tailnet whatever the route says, `tailnet` is read back as `true`, and "no way in" is not an error. The stored switches only act on the `.local` name and without a home domain. The UI has no switches for them. |
| `forwardAuth` | Yard sign-in in front of the app. On **create**, left out means `true` for a route that is not a suite app's, not public and without `homeHttp`; an explicit value is kept. On a **public** route that is not a suite app's it needs the gate on, see below. |
| `keyedDoors` | On a suite app's route: the app's own key-checked paths (share links, sync, Cast) skip Yard's sign-in. Off by default. Only the paths in Yard's suite catalogue count, never ones sent here; `400` on a route that is not a suite app's. Harbour: `/s/*`, `/dav/*`, `/.well-known/caldav`, `/.well-known/carddav`, `/api/feed/*` (the published-calendar feed, a 256-bit token in the path). Drift: `/s/*`, `/r/*`, `/f/*`, `/api/public/{s,r,r-tus,f}/*`, `/dav/*`, `/assets/*`. Reel: `/stream/*`. Lighthouse: none. |
| `homeHttp` | The name also answers plain `http://` to home-network clients. Needs `home` and a `.local` name; refused with `forwardAuth`. Off by default. Port 80 proxies it for the home ranges only; everyone else on that name gets the redirect to HTTPS. |
| `rateLimit` | Asks for failed sign-ins to be slowed down. Stored, but the proxy has no module for it (see the checklist). |
| `checklist` | What the person confirmed for going public. |
| `problem` | Why the route is not served right now (its container is not running…), `""` while it is. The route stays saved, and its `.local` name stays published. |
| `publicStatus` | Only on a route that faces the internet now: the four stations, below. Absent otherwise. |
| `publicChecklist` | The checklist as it stands. `state` is `yes`, `no`, `off` or `unavailable`; `ready` is true when every `required` item is `yes`. |

**Yard's sign-in and public routes.** `forwardAuth` with `public` on a route that is not a suite app's is allowed while the gate (Sign in from the internet) is on, like an access list in front of a proxy host: the visitor is sent to the gate's sign-in name, and whoever the Access matrix allows gets in (admins always; a member when ticked for that app, see the matrix column in [suite-accounts.md](suite-accounts.md)). With the gate off, create and update refuse it with `400` "Turn on Sign in from the internet first, or let the app's own login guard it."; a route that already has both when the gate goes off is kept and stays guarded in the proxy (nobody from the internet gets in; see `publicRoutes` below). Otherwise a public app that is not one of the suite's is guarded by its own login (`checklist.appLogin`).

**Public needs** `ready`: the app has its own login (or `forwardAuth` is on) and admin pages are blocked, both
confirmed by the person in `checklist`. A `.local` name cannot be public. Violations return `400`.

**Access.** The proxy serves a route to client addresses by way in: `home` the loopback, private, link-local and
unique-local ranges and the global IPv6 prefixes on-link on the box's own LAN interfaces (refreshed every minute); `tailnet` Tailscale's `100.64.0.0/10` and `fd7a:115c:a1e0::/48`; `public` everyone. Anyone else gets `403`.
A name that is no route gets `403` from public addresses and `404` from the home network. Yard's own name
(`<host name>.local`, and its `.ts.net` name when connected) always exists, serves home and tailnet only, and cannot
be made public. Yard also refuses any request the proxy forwards from a public address.

**Database admin paths.** On every route whose `app` is a suite app that runs on PocketBase (all of them), a
request for PocketBase's dashboard or its superuser-only API gets `403` unless the client is in the home or tailnet
ranges. The paths: `/_` and `/_/*` (dashboard); `/api/collections/_superusers` and `/*` (the superuser's
own sign-in, which must not be reachable from outside); `/api/collections`,
`/api/collections/import`, `/api/collections/meta/*` and the one-segment routes `/api/collections/<name>`,
`/<name>/truncate` and `/<name>/impersonate/*` (collection admin); `/api/settings`, `/api/logs`, `/api/backups` and
`/api/crons`, each with what is under it. Not blocked: `/api/collections/<name>/records`, the auth routes of the `users`
collection, `/api/realtime`, `/api/files` and the apps' own routes, which the apps' browsers call. The rule comes before forward auth and the app, applies on public routes too, and holds whether the app's
"Database admin" switch ([suite.md](suite.md)) is on or not: a public Harbour never exposes its dashboard. It is not a
field of the route and cannot be switched off from here.

**Suite routes and the gate.** A route whose `app` is a suite app follows the gate setting below, in the stored record and again in the proxy config. With the gate off it can't be made public (`400` "turn on Sign in from the internet first"), and one that was public is made non-public at the next reconcile. With it on, a public suite route is saved with `forwardAuth` on and its checklist answered (Yard's sign-in is in front and the superuser paths are closed), and the proxy forces forward auth on it whatever the record says. On a public suite name the superuser paths (`/_`, `/_/*`, `/api/collections/_superusers/*`, `/api/admins`, `/api/admins/*`, collection admin, settings, logs, backups, crons) answer `404` to **every** client, before forward auth and keyed doors. The sign-in name can't also be a route.

## GET /api/yard/network/gate and PUT /api/yard/network/gate

`GET`: admins. `PUT`: the owner only (`403` for any other admin: it decides what the internet can reach). `GET` answers `{gate: {enabled, host, url, paths, publicRoutes}}`; `url` is `https://<host>` while on, `paths` is the allowlist below as `"METHOD path"` lines, `publicRoutes` are the hosts of the public routes that need the gate (every public suite route and every public route with Yard's sign-in), so the page can say which get locked from the internet before the gate goes off. `PUT {enabled, host}` turns it on or off and saves the name (`host` is kept while off). The name must be lower-case DNS labels on your own domain: `400` for `.local`, `.ts.net`, one word, Yard's own name; `409` when a route already has it. Audited as `network.gate`; reconciles the proxy and tells the suite apps (`PUT /api/suite/config`). A `200` with `warning` means saved, proxy not updated yet.

Off (the default): no sign-in site exists and no suite app can be public. On: one more site, the sign-in name, with its own certificate (ACME, like any public name), served to **every** client address, home ones included, and answering only:

| Method | Path |
|---|---|
| GET, HEAD | `/`, `/forward-auth`, `/authorize` (the pages of Yard's single-page app), `/assets/*`, `/icons/*` (its files), `/api/yard/setup` (answers `{needed:false, gate:true}` on this name), `/api/yard/me` (who is signed in) |
| POST | `/api/yard/auth/login`, `/api/yard/auth/logout`, `/api/yard/auth/forward/grant`, `/api/yard/oidc/authorize` |

Everything else on that name is a `404` ("Not found"), in `gate.Allowlist` and so in the proxy config and again in Yard's `RefusePublic` (only for a request the proxy carries; a direct peer is refused `403`). Not on the list, on purpose: setup, password change and reset (`/password`, `/api/yard/me/password`), two-step enrolment, sessions, people, every admin and member API, PocketBase's own routes and the CA root.

**Headers and push routes in the proxy config.** On every route the config first deletes a client-sent `X-Yard-User` header, so only forward auth's own copy (a `2xx` from verify) reaches the upstream; this covers keyed doors and routes without forward auth. On a public suite name the suite push routes (`/api/suite/people*`, `/api/suite/roles`, `/api/suite/dbadmin`, `/api/suite/config`, `/api/suite/restore/*`) answer `404`, ahead of forward auth and keyed doors.

**Gate-scoped sessions.** A sign-in on this name makes a session whose token carries a signed `yardGate` claim. The session check makes any request with it anonymous unless method and path are on the list (and whenever the gate is off); `RequireAdmin` refuses it with `403` outright and `RequireUser` refuses it off the list. It passes forward-auth `verify` on suite routes (by the Access matrix) and, on a public route with Yard's sign-in that is not a suite app's, while the gate is on, for an admin or a ticked member; never on a route at home. The allowlist is unchanged: the grant call is already on it. Sign-in on this name needs the second factor for every account; a person without one gets `400` with the same generic message as a wrong password, so the answer never shows the password was right (the sign-in page says on this name, in a fixed line: "Signing in from outside needs two-step. Set it up in Yard at home."). Such a session lasts at most 7 days and ends after 12 hours unused ([auth.md](auth.md)). Two-step enrolment, turning it off, password changes and resets answer `403` on this name and from any public client address (`gate.HomeOnly`).

## GET /api/yard/routes

```json
{ "yardHost": "orchard.local", "routes": [ { "…": "route objects, by host" } ] }
```

## The names apps get

A deployed app with a web port gets a home route by itself. Its name is `<app>.local`; when another device already answers that name (a second server with Yard, for example) or another route has it, `<app>-<host name>.local`, such as `drift-orchard.local`. Yard asks the network through avahi, or with its own mDNS question while avahi does not run yet. A suite app is told its address before it starts, so its name is picked at install. When both names are taken the app runs without a route and the screens say that it has no address yet.

## POST /api/yard/routes

Body: `host`, `app`, `target`, `home`, `tailnet`, `public`, `forwardAuth` (optional, see the route object), `rateLimit`, `checklist`, `homeHttp`. Creates the route,
checks that no other device answers the `.local` name (resolved over mDNS before claiming it), pushes the proxy config
and publishes the name.

`201 {"route": {…}}`, with `"warning": "…"` when the route was saved but the proxy could not be updated (it is retried
every 30 s). `400` for an invalid route, `409` when the name has a route or another device on the network answers it
(`message` says who).

## PATCH /api/yard/routes/{id}

The same body and rules as create; replaces the route. `200 {"route": {…}}`, `404`, `400`, `409`.

## DELETE /api/yard/routes/{id}

`204`; `200 {"warning": "…"}` when the route was deleted but the proxy could not be updated. `404`.

## GET /api/yard/network/status

```json
{
  "proxyRunning": true,
  "error": "",
  "applied": "2026-10-28T09:14:02Z",
  "yardHost": "orchard.local",
  "names": ["orchard.local", "photos.local"],
  "localNames": true,
  "namesSetup": { "state": "ready", "error": "", "job": "" },
  "acme": { "directory": "https://acme-v02.api.letsencrypt.org/directory", "default": true, "email": "" },
  "hideHomeHttp": false,
  "hideCATrust": false,
  "homeDomain": "",
  "problems": { "ghost.local": "no container named ghost" }
}
```

`homeDomain` is the home domain (below), `""` when none is set. While one is set, `hideHomeHttp` and `hideCATrust` are `true`: the plain-HTTP switch is not offered for names under the domain and the CA trust page and steps are hidden, because those names have real certificates. Both stay `false` on a box with `.local` names only, and both features keep working there.

`error` is the last reconcile's error (the proxy down, a refused config). `names` are the `.local` names the box answers; `localNames` is `true` while Yard announces them and `false` once they are turned off (below), when `names` is empty. `namesSetup` is the install of avahi-daemon that `.local` names need: `state` is `""` (no name was published yet), `settingUp` (the job `job` runs `apt-get install -y --no-install-recommends avahi-daemon`, then starts the unit), `ready`, or `failed` with `error` (retried after 10 minutes; the same error is in `error` above). Only avahi-daemon is installed; avahi-utils and libnss-mdns are client tools Yard does not need.

## PUT /api/yard/network/local-names

Body `{"on": true|false}`. Admins (`RequireAdmin`). Turns the announcing of `.local` names on (the default) or off. `200 {"status": <the network status above>}`, plus `"warning"` when it was saved but the proxy could not be updated. `400` when turning it **off** with no home domain set (`"Set a home domain first: …"`): the names only go off while the apps have another address. Audited as `network.localnames.on` or `network.localnames.off`; it reconciles and tells the suite apps.

While off, every reconcile publishes no names (what was published is withdrawn) and never installs or starts avahi-daemon, `POST /api/yard/network/apply` does not set avahi up, and a route's `.local` name is not checked against the network. Yard does not stop avahi-daemon (it still answers the box's own `<host>.local`) and the share announcements are unchanged; the proxy keeps the `.local` sites. Removing the home domain turns the names back on.

## PUT /api/yard/network/ipv6-home

Body `{"on": true|false}`. Admins (`RequireAdmin`). "Count this network's IPv6 addresses as home", on by default; the status shows it as `ipv6Home`. On, the global IPv6 prefix (/48 to /64) of the interface that carries the box's default route is home, like 192.168.x.x. Off, no IPv6 prefix is home. Prefixes of other interfaces never count. `200 {"status": …}`; audited as `network.ipv6home.on` or `.off`; the prefixes are re-read and the proxy, Samba and apps re-applied at once.

## POST /api/yard/network/apply

Rebuilds and pushes the config now (also what runs at start-up, after every change and every 30 s). `204`, or
`502 {"message": "…"}`. Unlike the automatic runs it also sets up `.local` names: when avahi-daemon is missing or
stopped it starts the install job (`namesSetup` in the status reports it), even when no app has a name yet, because
avahi itself answers the box's own `<host>.local`. This is the wizard's and the Network page's "Set up local name".

## PATCH /api/yard/network/acme

Body `{"directory": "https://…", "email": "…"}`. The certificate authority for routes on your own domain, over ACME
HTTP-01 or TLS-ALPN-01 (needs ports 80 and 443 forwarded). Public names on a domain the home domain's DNS token can edit use DNS-01 with this directory instead. An empty
`directory` restores the default. `200 {"acme": {…}}` (with `"warning"` when saved but the proxy could not be updated), `400` when the URL is not `https://` or the address is not an e-mail address.

## GET /api/yard/network/public

What the person does on the router to make a route reachable:

```json
{ "lanAddresses": ["192.168.1.5"], "ports": [443], "dns01": true, "steps": ["Give this box a fixed address…", "…"] }
```

`dns01` is true when there is at least one public name and every public name gets its certificate over DNS-01 (see
below); `ports` is then `[443]` and the steps say nothing about port 80 and that Yard writes the DNS records. Otherwise
(also with no public name yet) `ports` is `[80, 443]` and the steps are the HTTP-01 ones: forward both, create
the name's record yourself.

## Internet access through the DNS token

With a home domain set, its DNS token also keeps the public names. A public route's name is **managed** when its zone
(the SOA walk of the home record) is one the token can edit: in the provider's zone list when it can list zones, else the
zone of the home domain itself (DuckDNS: never). For a managed name Yard

- writes `A <name> -> <public IPv4>` (TTL 5 minutes, through the libdns package of the provider; never `AAAA`, since no
  public IPv6 address is learned), checks it every maintenance tick (30 s), moves it when the address changes, and
  removes it when the route stops being public (or becomes a name under the home domain, or the gate goes off for a
  suite route), is deleted, the home domain is removed, or the sign-in name changes. A failed write or removal is retried
  every 10 minutes (at once with the home domain's check button). Only names Yard wrote are touched: it remembers each one
  with the address it wrote (`settings.publicDNS`), deletes the `A` record with that address only, and never changes
  another record of the zone, not even another record type on the same name. Writing replaces an `A` record the person had
  made by hand on that exact name;
- asks for the certificate over ACME DNS-01 through the same Caddy DNS module as the home wildcard, with the ACME
  directory of `PATCH /api/yard/network/acme` (production: no staging step), in a policy of its own, so port 80 is not
  needed for it.

Every other public name uses the person's own DNS record and HTTP-01 (ports 80 and 443). The public sign-in name
 counts as a public name. Names under the home domain are never public.

Audit entries: `network.publicDNS.write` and `network.publicDNS.delete` (target the name, detail the address).

### The stations (`publicStatus` on a route)

```json
{
  "name":        { "state": "ok", "detail": "blog.example.com points at 203.0.113.9." },
  "certificate": { "state": "pending", "method": "dns-01", "detail": "The proxy is asking for the certificate." },
  "router":      { "state": "unknown", "detail": "Not known until a check from outside gets through." },
  "reachable":   { "state": "unknown", "detail": "Not checked yet." },
  "checkedAt": ""
}
```

| Station | `state` | Meaning |
|---|---|---|
| `name` | `ok` | The record Yard wrote holds the home's current address. |
| | `pending` | Not written yet, or being moved to a new address, or the address is not known yet. |
| | `error` | The provider refused the write; `detail` has its message. Retried. |
| | `manual` | The name is not on the token's domain (or the provider cannot write records): point it at the address in `detail` yourself. |
| `certificate` | `issued` / `pending` / `error` | A valid certificate is on disk (`detail`: "Valid until …") / not yet / the last check saw it refused. `method` is `dns-01` (managed name) or `http-01` (the fallback, which needs port 80 forwarded). |
| `router` | `ok` / `unknown` | `ok` once a check has been answered at the name over TLS; `unknown` until then. A "no" does not make it anything else (hairpin). |
| `reachable` | `yes` / `no` / `unknown` | The last check. `unknown` while no check ran or while the name does not lead to the home. |

Reading routes makes no network request; the stations come from the last sync, the certificate files and the last check.

### POST /api/yard/network/public/check

Body `{"host": "blog.example.com"}`: any admin. `host` must be one of the box's public names now (a public route, or the
gate's sign-in name); anything else is `400`, so the box never opens an address a person typed. The box opens
`https://<host>/` itself (certificates verified, no redirect followed, six seconds) and asks a public resolver for the name:

```json
{ "host": "blog.example.com", "dns": "ok", "cert": "ok", "reachable": "yes", "detail": "The name answered over HTTPS with a valid certificate.", "checkedAt": "2026-12-03T12:00:00Z" }
```

- `dns`: `ok` (the internet answers the home's public address; with no address known, any answer), `wrong` (another address),
  `missing` (no answer).
- `cert`: `ok` (the request verified the certificate, or no one answered and a valid one is held), `pending` (the proxy
  answered the handshake but has no certificate yet, or nothing answered and none is held), `error` (the certificate was
  refused).
- `reachable`: `yes` (something answered over TLS at the name: a response, a certificate error or a TLS alert), `no`
  (refused, timed out, no route) or `unknown` (`dns` is not `ok`: the request would not go to the home).

**A "no" from inside is not proof.** The request leaves the box and has to come back to it through the router, which many
routers do not allow ("NAT loopback" or "hairpin"). The UI therefore offers a second check from a phone on mobile data. The
result is kept for the route's stations.

### GET /api/yard/network/public-ip and PUT /api/yard/network/public-ip

Any admin. The home's public IPv4 address, where it came from, and the settings that decide it:

```json
{ "publicIp": { "address": "203.0.113.9", "source": "tailscale", "lookupUrl": "https://ifconfig.co/ip",
  "defaultLookupUrl": "https://ifconfig.co/ip", "manual": "", "checkedAt": "2026-12-03T12:00:00Z", "error": "" } }
```

Order: a fixed address (`manual`), else **Tailscale** while it runs (`tailscale netcheck --format=json`, its `GlobalV4`),
else **one HTTPS lookup** at `lookupUrl` (a plain-text answer that must be a public IPv4 address: private, loopback,
link-local, tailnet and non-IPv4 answers are refused). `source` is `tailscale`, `lookup` or `manual`. The address is
learned only when a public name needs it (the maintenance tick, route changes) and at most every ten minutes; **a plain
GET never makes a request** and answers `address: ""` until something needed it. `GET …?refresh=1` learns it now. When
learning fails the last good address stays, `error` says why, and the records are left as they are.

`PUT` body `{"lookupUrl": "", "manual": ""}`: both are optional and replace the settings (empty `lookupUrl` is the default,
empty `manual` is "learn it"). `lookupUrl` must be `https://`, with a public host name or address and no user info; `manual`
a public IPv4 address; otherwise `400`. Saving forgets the learned address and brings the records up to date. `200 {"publicIp": {…}}`.

## GET /api/yard/network/certificates

The certificate the proxy holds for each public route, for the gate's light and "Valid until …" (read only; Yard opens the certificate, never its key):

```json
{ "certificates": [
  { "domain": "blog.example.net", "issuer": "", "notBefore": "", "notAfter": "" },
  { "domain": "vault.example.net", "issuer": "R11", "notBefore": "2026-10-01T00:00:00Z", "notAfter": "2027-01-01T00:00:00Z" }
] }
```

One entry per route with `public` on, sorted by `domain`. The certificate is `<proxy data>/caddy/certificates/*/<domain>/<domain>.crt`; with several issuers the one that expires last is used. `issuer` is the issuing authority's common name (else its first organisation). The three fields are empty strings while the proxy has no certificate for the domain yet (not issued, or the route was just added). Dates are RFC 3339 in UTC. Tailscale certificates are not listed.

## Local CA

### GET /api/yard/network/ca

```json
{
  "certificate": { "subject": "Yard local CA", "notBefore": "…", "notAfter": "…", "sha256": "AB:CD:…", "file": "yard-local-ca.crt" },
  "platforms": [ { "id": "mac", "name": "Mac", "steps": ["…"] } ]
}
```

`platforms` are the "trust it on your devices" steps for `mac`, `windows`, `ios`, `android` and `linux`. `503
{"message": "…"}` until Caddy has created the CA (after the first route or the first start of the proxy).

### GET /api/yard/network/ca/root.crt

The root certificate as `application/x-x509-ca-cert`, attachment `yard-local-ca.crt`. Only the certificate, never the key.

**No session needed from the home network or tailnet.** A certificate is public by nature, and a phone must be able to
trust Yard before it signs in, so this endpoint answers without a token when the client address is loopback, private
(RFC 1918), link-local, unique-local, or a Tailscale address (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`). The client address
is decided as for the public-address refusal: behind yard-proxy (a loopback peer) it is the last `X-Forwarded-For` entry
Caddy added; from any other peer the header is ignored. Any other address needs an admin session (`401`/`403`; forwarded
public requests are refused earlier with `403`). `GET /api/yard/network/ca` (the trust steps) stays admin only.

### GET http://<host>.local/ca

The same file over plain HTTP, served by the proxy's port-80 server on Yard's own name only, so a device can fetch the
root before it trusts the HTTPS name. Caddy answers `403` to clients outside the home and tailnet ranges and rewrites the
request to the endpoint above, which checks the address again. Every other path on port 80 gets a `308` redirect to HTTPS
(Caddy's own redirects are off so this path can stay plain). The sign-in page links to the download as "Trust Yard on this device".

## Forward auth

For routes with `forwardAuth`, Caddy asks Yard before every request. The browser flow:

1. Caddy calls `GET /api/yard/auth/verify` with the original method, URI and host in `X-Forwarded-*`.
2. No valid cookie: a browser navigation gets `302` to `https://<yard host>/forward-auth?rd=<original url>`, anything
   else `401`. The same answer sets the cookie `__Host-yard_fa_state` (random, ten minutes, `HttpOnly`, `Secure`, `SameSite=Lax`) on the app's name and adds its value to `rd` as `_yard_state`. Caddy passes that answer on. `<yard host>` follows the visitor's name: Yard's name under the home domain
   for a `<prefix>.<domain>` visitor, Yard's `.local` name otherwise.
3. The UI page at `/forward-auth`, once the person is signed in, calls `POST /api/yard/auth/forward/grant` and navigates to the URL
   it returns.
4. That URL is on the app's own name; Caddy hands `/.yard/auth/callback` to Yard, which sets the cookie and redirects to the page the person wanted.

### GET /api/yard/auth/verify

**Exception to "every handler starts with `RequireAdmin`".** The proxy holds no Yard token, so this handler answers
allow or deny and returns no data: `204` with `X-Yard-User: <account>` to let the request pass; `302` or `401` to
deny; `429` with `Retry-After` for an address that presented 10 bad cookies in 5 minutes; `403` to any peer that is not
the proxy on loopback. It accepts only the opaque cookie `yard_fa`, scoped to one host, and re-checks the person's Yard
session on every request, so signing out of Yard ends access. **Who passes:** on a suite app's route, the person
whose session it is, at any role, when the Access matrix gives them that app, looked up on every request with nothing
cached (removing the tick locks them out on their next request; a person without it gets `403`, not another sign-in); on
any other route an admin, or a member the matrix ticks for the route's app (a route without an app slug opens for admins only), at home and from the internet; a gate-scoped session only on a public route while the gate is on. A browser navigation without a cookie is
sent to `https://<sign-in name>/forward-auth?rd=…` for any public route with Yard's sign-in while the gate is on, and to Yard's own name
otherwise (so with the gate off a public app's visitors are sent to a name the internet cannot reach: fail closed).

### POST /api/yard/auth/forward/grant

Any signed-in person (`RequireUser`). Body `{"rd": "https://docs.local/inbox"}`; the host must be a route with `forwardAuth` (a public suite route always counts). For a suite app's route the caller must have that app in the Access matrix (`403` "Your Yard account does not have this app." otherwise); for any other route the caller must be an admin, or a member who has that app in the matrix. A session from the public sign-in name passes only on suite routes and on public routes with Yard's sign-in. `rd` must carry the `_yard_state` the redirect added (`400` without it); the grant takes it out of `rd` and binds the code to it. Returns
`{"url": "https://docs.local/.yard/auth/callback?code=…&rd=%2Finbox"}`. The code works once, for that host, for a minute. `400` otherwise.

### GET /api/yard/auth/forward/callback

**Exception, as above.** Reached through the proxy on the app's name. Swaps the one-time code for the cookie
(`HttpOnly`, `Secure`, `SameSite=Lax`, seven days; the value is random and never the person's Yard token, because the
app behind the proxy sees its cookies) and redirects to `rd`, which must be a path on the same name. `403` for a bad,
used, expired or other-host code, and for a code whose state does not equal the browser's `__Host-yard_fa_state` cookie (a code made by someone else and sent as a link; the code is consumed either way, and the state cookie is cleared after a good sign-in).

Rate limiting of failed sign-ins on an app's *own* login page needs a Caddy module the proxy image does not have, so it is
not offered (`rateLimit` shows `unavailable` in the checklist). Yard slows down only the forward-auth check above.

## Home domain

One setting, `home.example.com`, makes every app reachable under a real name with a real certificate, on the home
network and (with Tailscale) away from it. The person gives three things: a DNS provider, its credentials and the
domain. Yard does the rest:

- one prefix, two names: a route named `<prefix>.local` also answers `<prefix>.<domain>`; Yard itself
  (`<host name>.local`) answers `<host name>.<domain>`. There is no separate domain label: renaming the route (or the host name) renames both names,
  and a route or Yard name whose prefix is already taken under the domain is refused (`400`). The `.local` names keep working beside them. Only names one label
  below the domain exist (`photos.home.example.com`); the aliases are computed, not stored as routes. A route typed by
  hand under the domain (`photos.home.example.com`) is an ordinary route with the same rules.
- one wildcard certificate `*.<domain>` from Let's Encrypt over ACME DNS-01, through the provider's API (the
  `yard-proxy` image carries the twelve caddy-dns modules). It is requested from Let's Encrypt **staging** first; once a
  staging certificate exists Yard switches to production (stored as `homeCertProd`). A custom CA set under
  `PATCH /api/yard/network/acme` is used as it is, with no staging step.
- Yard writes `*.<domain> A <the box's LAN IPv4>` through the provider (zone found by an SOA walk up the labels) and
  rewrites it when the address changes (checked every 30 s). A provider whose API cannot write it, or a write that
  fails, leaves the record in state `manual` or `error` with the exact record to type by hand. DuckDNS is the one
  provider with no zone: its single `A` record on the domain answers every name below it.
- with Tailscale running, Yard runs `tailscale set --advertise-routes=<LAN IP>/32`, **keeping the routes already
  advertised**, and reports whether the tailnet's admin approved it (the node's `PrimaryRoutes` or `AllowedIPs`).
  Approval is done by a person at `https://login.tailscale.com/admin/machines`. The `/32` Yard advertised is
  remembered in `settings.homeRoute`. When the box's address changes, Yard withdraws that old `/32` (the other
  advertised routes stay) and advertises the new one; removing the home domain withdraws it too. Approval is per route,
  so a changed address needs the new route approved again in the Tailscale admin, and the status says so.
- routes under the domain default to the Tailnet way in for suite apps, and a name under the domain is **never public**:
  the route rules refuse `public` and `homeHttp` on it (`400`), `Build` clears both again, the sign-in name of the gate
  cannot be under the domain, and a public route under the domain blocks saving it. Names under the domain point at a
  private address, so nothing about them faces the internet.

Credentials are **write-only**. They are sealed at rest like registry tokens (`settings.homeCreds`) and never returned by
any endpoint. They are, however, part of the config Yard pushes to the proxy (Caddy needs them for the DNS challenge),
so they also sit in the proxy's own autosave file in its data directory.

Reading the status and the provider list needs a signed-in admin (`RequireAdmin`). Everything that stores or uses DNS
credentials (`PUT`, `DELETE`, `POST …/domains`, `POST …/test`) is the owner's (`RequireOwner`, `403` for another admin), like
the gate setting.

### The status object

```json
{
  "configured": true,
  "domain": "home.example.com",
  "provider": "infomaniak",
  "providerLabel": "Infomaniak",
  "credentialsSet": true,
  "apps": [
    { "app": "yard", "host": "orchard.home.example.com" },
    { "app": "immich", "host": "photos.home.example.com" }
  ],
  "cert": { "state": "staging", "staging": true, "issuer": "(STAGING) Ersatz Eggplant R11", "validUntil": "2027-03-02T10:00:00Z", "error": "" },
  "record": {
    "state": "ok", "error": "", "value": "192.168.1.5", "checkedAt": "2026-12-03T12:00:00Z",
    "publicResolves": true, "routerResolves": false,
    "nameProblems": [{ "name": "orchard.home.example.com", "routerAnswer": "203.0.113.84", "publicAnswer": "192.168.1.5" }],
    "nameHint": "orchard.home.example.com still resolves to 203.0.113.84. That is usually an answer cached from before the home domain existed (for example from a wildcard on example.com), which clears within an hour, or a separate record for that name at your DNS provider.",
    "parentWildcard": "example.com",
    "cacheNote": "Your DNS has a wildcard on example.com, so names looked up before the home domain was set may stay cached for up to that record's TTL.",
    "rebindingHint": "Your router does not hand out names that point to a home address (DNS rebinding protection). Allow home.example.com in the router's DNS or rebinding settings, or point your devices' DNS at a resolver that does.",
    "manual": null
  },
  "tailscale": { "running": true, "route": "192.168.1.5/32", "advertised": true, "approved": false, "adminUrl": "https://login.tailscale.com/admin/machines", "error": "" },
  "hideHomeHttp": true,
  "hideCATrust": true,
  "error": ""
}
```

With no domain set: `configured: false`, `apps: []`, `cert.state: "none"`, `record.state: "pending"`, and both `hide…` flags
`false`. `error` is why the stored setting cannot be read or applied (for example the secret key is unavailable).

| Field | Meaning |
|---|---|
| `cert.state` | `pending` (asked for, not issued yet), `staging` (issued by the staging CA; production follows on its own), `production` (valid; `validUntil` and `issuer` filled), `error` (`error` is the last proxy reconcile's error). `staging` is `true` while the wildcard is still requested from the staging CA. Read from the certificate files in the proxy's data directory. |
| `record.state` | `pending` (not written yet), `ok`, `manual` (the provider's API cannot write the record) or `error` (`error` has the provider's message; retried every 10 minutes). In `manual` and `error`, `manual` is `{ "name": "*.home.example.com", "type": "A", "value": "192.168.1.5" }`, the record to type. |
| `record.publicResolves` | A public resolver (1.1.1.1, 9.9.9.9) returns the LAN address for a fresh random name `yard-probe-<8 hex>.<domain>` (under the wildcard, so no cached answer skews it). |
| `record.routerResolves` | The box's own resolver (the router's, from `/etc/resolv.conf`) does, for a fresh probe name too. `publicResolves` true with `routerResolves` false fills `rebindingHint`: the router drops answers that point at a private address. Both are checked every 5 minutes. |
| `record.nameProblems` | Real names Yard hands out (Yard's name and every route's name) that give another address through the router or the internet: `{name, routerAnswer, publicAnswer}` (an answer is the first address, `""` for none). `nameHint` explains the first one: a cached answer from before the home domain existed (clears within an hour) when the public answer is right, or a separate record at the DNS provider when the public answer is wrong too. `[]` and `""` when all is well. |
| `record.parentWildcard` | The parent domain when a random name under it resolves publicly (a wildcard of its own), else `""`. `cacheNote` then warns that names looked up before the home domain was set may stay cached for up to that record's TTL. |
| `appsPending` | `[{"app": "drift", "name": "Drift"}]`: the deployed suite apps whose environment differs from what they would get now (`<PREFIX>_PUBLIC_URL`, `_SUITE_APPS`, `_YARD_URL`). Filled after a domain is set or changed, and also with no domain set, for apps still on the names of a removed one. `[]` when nothing waits. |
| `tailscale` | `running` is Tailscale connected; `route` the `/32` (empty without a LAN address); `advertised` is Yard's route set on the node; `approved` is the tailnet's admin accepting it; `adminUrl` is where to do that. All false while Tailscale is not connected. |

### GET /api/yard/network/home-domain

`{"homeDomain": <status>}`.

### GET /api/yard/network/home-domain/providers

`{"providers": [ … ]}`, in the order the form lists them. Each:

```json
{
  "id": "infomaniak", "label": "Infomaniak", "guided": true, "steps": [],
  "scopes": "domain:read, dns:read, dns:write", "caddyModule": "infomaniak", "zoneIsDomain": false,
  "fields": [ { "name": "api_token", "label": "API token", "secret": true, "optional": false, "multiline": false, "default": "", "help": "…" } ]
}
```

The twelve providers and their fields (`name` is the key in the credentials objects below; `*` secret, `?` optional):

| id | fields |
|---|---|
| `infomaniak` | `api_token*` (scopes `domain:read`, `dns:read`, `dns:write`) |
| `cloudflare` | `api_token*`, `zone_token*?` |
| `desec` | `token*` |
| `hetzner` | `auth_api_token*` |
| `ovh` | `endpoint` (default `ovh-eu`), `application_key`, `application_secret*`, `consumer_key*` |
| `transip` (guided: `steps` come first) | `login`, `private_key*` (multi-line) |
| `gandi` | `bearer_token*`, `sharing_id?` |
| `porkbun` | `api_key*`, `api_secret_key*` |
| `netcup` | `customer_number`, `api_key*`, `api_password*` |
| `ionos` | `api_token*` |
| `duckdns` (`zoneIsDomain`) | `api_token*` |
| `route53` | `access_key_id`, `secret_access_key*`, `region?` (default `us-east-1`) |

### POST /api/yard/network/home-domain/domains

Body `{"provider": "infomaniak", "credentials": {"api_token": "…"}}`. Lists the domains the credentials can manage, for
the picker: `{"listed": true, "domains": ["example.com"]}`. `listed: false` with an empty list means the provider cannot
say (the form asks for a typed domain); the same with `"error": "…"` means the provider refused. Providers that implement
libdns's zone listing answer from it; Infomaniak has none, so Yard asks its public API (`GET /2/domains/domains`, Bearer
token, scope `domain:read`). `400` for an unknown provider or missing fields; a token the provider refuses is `400` for
Infomaniak and `200` with `error` otherwise. While a home domain is saved, a secret left empty or `"********"` means "the
stored one" when the provider is the same.

### PUT /api/yard/network/home-domain

Body `{"provider": "infomaniak", "domain": "home.example.com", "credentials": {"api_token": "…"}}`. Saves and applies:
writes the address record, pushes the proxy config, advertises the Tailscale route. Secrets left empty or `"********"`
keep the stored value while the provider is unchanged. `200 {"homeDomain": <status>}`, plus `"warning"` when it was saved
but the proxy could not be updated. `400` for an unknown provider, missing or unknown credential fields, a domain that is not
a real DNS name (`.local`, `.ts.net` and single words are refused), the sign-in name of the gate being under the domain,
or a public route under the domain. Changing the domain or the provider restarts the staging-then-production sequence.
The record's own success or failure is in the returned status (`record`), not an HTTP error. Audited as `network.homeDomain`.

### POST /api/yard/network/home-domain/test

Body as for save, or empty to test the saved setting. Finds the zone, writes the TXT record `_yard-check.<domain>` and
deletes it again, stopping at the first failure:

```json
{ "ok": true, "steps": [ { "step": "zone", "ok": true, "detail": "example.com" }, { "step": "write", "ok": true, "detail": "_yard-check.home.example.com" }, { "step": "delete", "ok": true, "detail": "" } ] }
```

`step` is `zone`, `write` or `delete`; on failure the last step has `ok: false` and the provider's message in `detail`.
`200` either way; `400` for bad input or no saved setting when the body is empty.

### POST /api/yard/network/home-domain/check

Owner only, no body. Runs the maintenance pass now instead of waiting for the next tick: writes the address record when
it is missing or out of date (also when a failed write is still in its ten-minute pause), checks the tailnet route and
asks the two resolvers again. Answers like `GET /api/yard/network/home-domain`: `200 {"homeDomain": {…}}`. With no home
domain set it does nothing and answers the unconfigured status. A second check within 10 seconds of the last one is
refused: `429 {"message": "…"}` with `Retry-After` in seconds.

### GET /api/yard/network/home-domain/detect?domain=<name>

Owner only. Looks up the NS records of the domain (walking up to its last two labels, so `home.example.com` finds
`example.com`'s) at public resolvers and maps the nameservers to a provider id of the registry, to pre-select it in the
form:

```json
{ "provider": "infomaniak", "nameservers": ["ns1.infomaniak.ch", "ns2.infomaniak.ch"] }
```

`provider` is `""` when the nameservers are unknown or belong to different providers; the form then asks. The table
(suffix to provider): `infomaniak.ch|.com` Infomaniak; `ns.cloudflare.com` Cloudflare; `desec.io|.org` deSEC;
`hetzner.com|.de`, `first-ns.de`, `second-ns.de|.com` Hetzner; `ovh.net|.com|.ca` OVH; `transip.net|.nl|.eu` TransIP;
`gandi.net`, `porkbun.com`, `netcup.net|.de|.eu`, `ui-dns.com|.de|.org|.biz` (IONOS), `duckdns.org`; names containing
`.awsdns-` Route 53. `400` when `domain` is not a domain name. A failed lookup (no network) is `200` with
`"provider": ""`, empty `nameservers` and `"error": "…"`.

### DELETE /api/yard/network/home-domain

Owner only. Clears the setting and the stored credentials and reconciles; the aliases and the wildcard leave the config.
Yard also tries to delete the `*.<domain>` A record it wrote, best effort: a failure does not stop the removal and is
reported in `warning`. `204`; `200 {"warning": …}` when the record could not be deleted or the proxy could not be updated. Audited as
`network.homeDomain.remove`.

### POST /api/yard/network/home-domain/apply-apps

Owner only. Gives the suite apps the names of the home domain (or, with no domain, their `.local` names again): one audited
job (`suite.home-apps`, see [jobs.md](jobs.md)) rewrites the apps in `appsPending` and recreates them one at a time, each about a
minute. An app's address is `https://<prefix>.<domain>` for its route's `<prefix>.local`, Yard's `https://<host name>.<domain>`;
without a domain the `.local` names (an address given at install that is not a domain name stays). Yard never does this
by itself: setting, changing or removing the domain only fills `appsPending`, and the automatic sync leaves such an app alone
until this call. `202 {"job": {"id": "<id>"}}`; with nothing pending the job finishes at once. People sign in again on the new names
(installed web apps and passkeys made on `.local` are made again). Sign-in with Yard (`/api/yard/oidc/authorize`) accepts an app's
redirect on both its `.local` name and its domain name, before and after, so nobody is locked out mid-switch or when the internet is down.

## Tailscale

### GET /api/yard/tailscale

```json
{
  "installed": true,
  "state": "Running",
  "authURL": "",
  "tailnet": "jelle@example.com",
  "name": "orchard.tailnet-jelle.ts.net",
  "https": true,
  "certReady": true,
  "devices": [ { "name": "orchard", "dnsName": "…", "os": "linux", "ips": ["100.64.0.1"], "online": true, "lastSeen": "…", "self": true } ]
}
```

`state` is tailscaled's (`NeedsLogin`, `Running`, `Stopped`, `Starting`) or `NotInstalled` / `NotRunning`. `https` is
whether the tailnet may issue certificates (turn on HTTPS on the DNS page of the Tailscale admin console);
`certReady` whether the proxy has one. Devices: this box first, then the others by name. Read from tailscaled's local
API socket (`/host/run/tailscale/tailscaled.sock`).

### POST /api/yard/tailscale/install

Starts the job `tailscale.install` (resource `host:apt`): adds Tailscale's apt repository (Ubuntu and Debian only), runs
`apt-get install tailscale`, starts `tailscaled`. `202 {"job": {"id": "<id>"}}`; follow it under [jobs.md](jobs.md). Nothing happens
when Tailscale is already installed.

### POST /api/yard/tailscale/login

Runs `tailscale up` and returns `{"authURL": "https://login.tailscale.com/a/…", "state": "NeedsLogin"}` to open in a browser;
`authURL` is empty and `state` is `Running` when the box is already connected. `409` when Tailscale is not installed.

### POST /api/yard/tailscale/logout

`tailscale logout`. `204`.

### POST /api/yard/tailscale/cert

Gets or renews the certificate for this box's `*.ts.net` name with `tailscale cert` (nothing is done while the current one has
more than 30 days left; Yard also checks twice a day). The proxy then serves Yard itself on that name. `204`; `409` when the
box is not connected; `502 {"message": "…"}` with the reason otherwise (usually HTTPS not enabled for the tailnet).

A tailnet issues one certificate per machine name, not wildcards, so per-app `*.ts.net` names are not offered; the
Tailnet way in lets tailnet client addresses reach a route on its own name. With a home domain, Yard also advertises the
box's LAN address to the tailnet as a `/32` route (see Home domain) so those names work away from home.
