# Private registries

Sign-ins for registries that hold private images. Yard uses them for update checks (the registry client in
`backend/internal/updates`) and for `docker compose pull` / `up` during deploys, updates and recreates. Code:
`backend/internal/registries`. UI: the Registries card on Docker > Images.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

**Storage.** One record per registry in `registry_credentials` (migration 013): `host`, `username`, `secret`. The secret
(password or access token) is sealed with `internal/secrets`, hidden from PocketBase's own API, never logged, never in
an audit record (those carry the registry and user name only) and always returned as `********`.

**From the install.** When Yard takes in the GitHub token that `install.sh` leaves for a private image (see [selfupdate.md](selfupdate.md#private-image-the-token-from-installsh)), it also stores it here as the `ghcr.io` sign-in with user name `yard` (audit `registry.save`, actor `install`), unless a `ghcr.io` sign-in exists already. This happens at start-up before the proxy is first started, so `yard-proxy` and the apps can pull.

**Registry names** are normalized as image references name them: `https://GHCR.io/` becomes `ghcr.io`; `index.docker.io`,
`registry-1.docker.io` and `hub.docker.com` become `docker.io`. A port is kept (`nas.lan:5000`).

**For docker.** After every change (and at start-up) Yard writes `/srv/yard/registries/config.json` (`{"auths": {...}}`, base64
`user:secret`, Docker Hub under `https://index.docker.io/v1/`) through the file gateway, mode 600 in a 700 directory, and
removes it when the last sign-in goes. While any sign-in exists, docker commands run by Yard get
`DOCKER_CONFIG=/srv/yard/registries` in their environment. The host's and the container's own `~/.docker` are not used.

## GET /api/yard/registries

```json
{ "registries": [ { "host": "ghcr.io", "username": "jelle", "secret": "********" } ] }
```

## POST /api/yard/registries

Body `{"host": "ghcr.io", "username": "jelle", "secret": "ghp_…"}`. Adds the sign-in, or replaces the one for the same
registry; for an existing registry an empty or masked `secret` keeps the stored one. Returns `{"registry": {…masked}}`,
plus `"warning"` when it was saved but the docker file could not be written. `400` for a bad name, a user name that is
empty or contains a colon, or a missing secret on a new sign-in.

## POST /api/yard/registries/{host}/test

Asks the registry whether the stored sign-in works: a `GET` on `/v2/` (ghcr.io answers `HEAD` there with 405), then, answering the registry's own challenge,
a token request signed in with the credentials (Bearer) or a Basic header, then the `GET` again with the token.
`200 {"ok": true}` or `200 {"ok": false, "message": "…"}` (rejected, or the registry could not be reached). `404` when no
sign-in is stored for `{host}`.

## DELETE /api/yard/registries/{host}

`204`; `404` when none is stored. `200 {"warning": "…"}` when removed but the docker file could not be updated.
