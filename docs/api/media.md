# Media stack API

The media apps are entries of the pre-built apps catalogue ([prebuilt.md](prebuilt.md)), section `media`. This page is what Yard serves for them. Every endpoint needs an admin. Code: `backend/internal/media` (setup, keys), `backend/internal/catalogue/media_*.go` (one recipe per app). The recipes are tested against exchanges recorded from the real apps (`backend/internal/catalogue/testdata/media/<app>/NN-*.json`, secrets as placeholders).

## Entries

The media apps are catalogue entries, section "media", id: `sabnzbd`, the Usenet downloader. Reel ([suite.md](suite.md#reel-and-the-media-stack)) is the films-and-series app that uses it. `GET /api/yard/prebuilt` lists it like the Yard apps ([prebuilt.md](prebuilt.md)).

## Setup

`POST /api/yard/media/setup`

```json
{ "apps": ["sabnzbd"],
  "user": "jelle", "password": "…(≥10)", "filesDisk": "<serial, optional>" }
```

The answer is 202:

```json
{ "jobs": [ { "app": "sabnzbd", "jobId": "…" } ] }
```

- Yard keeps the password sealed only until the setup finishes, then forgets it.
- One job per app: prepare the config before the first start, deploy, wait for health, configure.
- Jobs show in the existing jobs store/topic.
- **Release:** each app starts on the newest release in its image's registry that was built at least 14 days ago (the `created` time in the image config), looked up through the same registry client as app updates. A release has the shape of the bundled tag (so `5.1.3-ls278` admits `5.1.4-ls280`, never `develop-…`, `-rc` or `latest`), is not below the bundled tag and keeps the bundled major version, because the recipes are tested against it; a new major version comes with a Yard release that bundles it, and the app's normal updates still offer it. Any registry error, timeout (15 s per app) or missing date leaves the bundled tag, with one warning in the log; the setup never fails for it. The chosen tag is written into the app's compose file, shown as its version, and logged in the app's job ("SABnzbd starts on release …"). Later updates use the normal flow.

## One app

- `GET /api/yard/media/{id}` answers `{ "user": "jelle", "apiKey": "••••3f9a" }`.
- `POST /api/yard/media/{id}/password` with `{ "password": "…" }` starts a job.
- `POST /api/yard/media/{id}/key/reveal` answers `{ "apiKey": "…" }`. It is audited as `media.key.reveal` and never logged.
- `POST /api/yard/media/{id}/key/rotate` starts a job that makes a new key.
- Removing a media app (the existing app removal) makes Yard forget its user, key and rows. The media tree on the Files disk is never deleted.

## Answers

Every endpoint that starts a job answers `202` with `{"job": {"id": "…"}}`, except setup (`jobs`). `GET /api/yard/media/{id}` and the key reveal answer `200`; the reveal sets `Cache-Control: no-store`. An app that is not installed answers `404`, a refused choice or password `400`.

## Layout and running

- **Files:** one tree on one Files disk, `/mnt/<files>/media-stack/{usenet/{incomplete,complete/{reel-series,reel-films}},media/{tv,movies}}`, owned by `yardshare`. SABnzbd mounts it as `/data` (long syntax, `create_host_path: false`).
- **State:** each app's `/config` is state, at `/srv/yard/apps/<id>/config`.
- **Users:** PUID/PGID are yardshare's ids, `UMASK=002`.
- **Network:** the external Docker network `yard-media`, which Yard creates. Each app joins it with its id as alias, and reaches the others at `http://<id>:<port>`.
- **Reel**, a suite app ([suite.md](suite.md#reel-and-the-media-stack)), mounts the same tree as `/data`, runs as yardshare and joins `yard-media`. Its install makes the tree, the account and the network when no media app has, and a later setup joins Reel's tree (the tree in use is read from the media apps' and Reel's compose files). See "Reel and SABnzbd" below.


## Pinned images

| App | Image | Floor |
|---|---|---|
| SABnzbd | `lscr.io/linuxserver/sabnzbd:5.1.3-ls278` | 5.1.3 |

The bundled release is the floor, and the tag used when the registry cannot be asked. The compose files are embedded (`backend/internal/catalogue/files/<id>.yml`): each publishes the web port on `127.0.0.1` (SABnzbd 8085), labels `yard.web-port`, mounts `/data` as a long-syntax bind with `create_host_path: false` and `yard.files: /data`, keeps `/config` in `./config` under the app's directory, and joins `yard-media` as an external network with its id as alias. The LinuxServer images take `PUID`, `PGID` and `UMASK=002`.

## What Yard writes and calls, per app

Everything below was run against the real app; a call that was not recorded is not made.

| App | Before the first start (hostfs, owned by yardshare) | After it answers |
|---|---|---|
| SABnzbd | `sabnzbd.ini` with `[misc]` only: `api_key`, `nzb_key`, folders, `host_whitelist`, user and password (SABnzbd keeps the password in plain text: the file is 0600) | Categories `reel-series` and `reel-films`, **set twice**: the first `set_config` creates the default set and loses the `dir`, so Yard reads back and sets again until the read-back is right |

Every Configure reads first, compares and writes only a difference.

## Passwords, keys and what Yard keeps

- The sign-in password is held sealed, in memory, for the jobs of the request and wiped when the last one ends. It is never in a record, a log or an audit entry.
- Yard makes SABnzbd's API key (32 hex characters) and seals it in `media_apps` (migration 031).
- A password reset stops SABnzbd, rewrites the plain password in its file and starts it again (SABnzbd rewrites the file on exit).
- Rotating SABnzbd's key writes its file with the container stopped.
- Audit actions: `media.setup`, `media.password`, `media.key.reveal`, `media.key.rotate`, `media.folders.match`. None carries a password or a key.

## Folders

`<Files disk mount>/media-stack` (on the system disk, when it is the only Files disk: `/srv/media-stack`), recorded as the folder "Media stack", owned by `yardshare` (`hostfs.Own`, then each folder of the tree through `hostfs.MkdirAll`). The `yardshare` account is made with `useradd` through hostexec, as the shares do, when it is not there. Later setups reuse the folder the installed apps already mount: a second disk is refused, because downloads and media must stay on one filesystem. The `yard-media` network is made through the Docker engine client (`POST /networks/create`; asking again is safe).

## Reel and SABnzbd

Either install order ends in the same place: SABnzbd has Reel's categories, both containers mount the same `/data`, and Reel holds SABnzbd's address (`http://sabnzbd:8080`) and key.

- **Categories.** SABnzbd's setup makes `reel-series` and `reel-films` (Reel's `sabnzbd.category_series` and `sabnzbd.category_films`), each with its own name as folder below `/data/usenet/complete`, and the folders `usenet/complete/reel-series` and `reel-films` in the tree. Download and complete folders are `/data/usenet/incomplete` and `/data/usenet/complete`, the same paths in Reel's container, so an import is a hardlink.
- **SABnzbd first.** Reel's install joins the tree SABnzbd mounts and is given the address and key ([suite.md](suite.md#reel-and-the-media-stack)).
- **Reel first.** Reel's install joined the tree and took the two SABnzbd lines out of its compose file. SABnzbd's setup then uses Reel's tree, and when it has finished the setup job adds the two variables to Reel's compose file and sealed `.env` and recreates Reel (Reel copies them into its settings while those are empty). A Reel that has the lines is left alone.
- **A new SABnzbd key** is refused with 400 while Reel is installed: Reel copies the key once and Yard cannot change it there.
- **Folders.** `GET /api/yard/media/{id}` also answers `"folders": { "uses": [ { "app", "name", "path", "disk" } ], "problem": "…" }`: the `/data` source of SABnzbd and Reel, when installed. `problem` is a sentence naming the differing folders and disks, empty when they are all the same. `POST /api/yard/media/folders/match` starts a job (`media.folders`, audited as `media.folders.match`) that changes the `/data` source of every app that differs to the folder Reel uses and recreates it; it answers 400 when they already match. Nothing is moved or deleted. Moving the folder itself is a move ([moves.md](moves.md)), which points every app at the new place.

## Errors

`400` carries `{"status", "message"}` with the sentence to show. `404` is an app that is not installed. `409` is a missing disk (`disks` names it). Setup refuses before it changes anything: no folder, no network, no job.
