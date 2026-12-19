<p align="center"><img src="frontend/public/icons/app-icon.svg" alt="" width="96" height="96"></p>

<h1 align="center">Yard</h1>

<p align="center"><b>Your complete self-hosted suite, on one home server.</b></p>

<p align="center">
  <a href="https://github.com/jessevl/yard/actions/workflows/check.yml"><img src="https://github.com/jessevl/yard/actions/workflows/check.yml/badge.svg" alt="Checks"></a>
  <a href="https://github.com/jessevl/yard/releases/latest"><img src="https://img.shields.io/github/v/release/jessevl/yard?color=C24F3B" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-6F6A64" alt="License: AGPL-3.0"></a>
</p>

Yard turns a mini PC, an old laptop or a NAS into a home cloud for the whole household. It looks after the disks, backups, network and updates, and installs a suite of apps that share one sign-in: files and notes, mail and calendar, reading, films and series. Everything stays on your own box.

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.webp"><img src="docs/screenshots/overview.webp" alt="Yard's overview: the state of the box, its apps and its disks"></picture>

## One box, one sign-in, every app

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/suite-dark.webp"><img src="docs/images/suite.webp" alt="The suite: Drift, Harbour, Lighthouse, Reel, Compass and your own apps, all running on Yard, which gives each one sign-in, a domain with HTTPS, backups, safe updates, disks and shares, and health alerts"></picture>

## Everything a self-hoster wants, built in

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/features-dark.webp"><img src="docs/images/features.webp" alt="One account per person, your own domain, private by default, backups that restore, updates without fear, disks and shares, watch the box, room for any app"></picture>

| | |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/access-dark.webp"><img src="docs/screenshots/access.webp" alt="Who may use which app"></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/storage-dark.webp"><img src="docs/screenshots/storage.webp" alt="Disks and what is on them"></picture> |
| **People.** Who may use which app, in one table. | **Storage.** Every disk, its health and what it is for. |

| | |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/backups-dark.webp"><img src="docs/screenshots/backups.webp" alt="Backups to a local disk and off-site"></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/network-dark.webp"><img src="docs/screenshots/network.webp" alt="App addresses"></picture> |
| **Backups.** A copy at home and one elsewhere. | **Network.** A name with HTTPS for every app. |

## Seamlessly integrated

Install Yard once. Every app you add from it is set up for you and joins the rest.

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/setup-dark.webp"><img src="docs/images/setup.webp" alt="Install Yard with one command, add the apps, add your people, and everything is covered by backups, updates and your domain"></picture>

- **Continue with Yard.** Every suite app signs people in with their Yard account. Who may use which app is set once, in People › Access.
- **One switcher.** Each app's sidebar lists the other apps on the box, Yard included.
- **Backups that know the apps.** A backup holds every app's data, and chosen files can go straight back into Drift.
- **Wired together.** Yard hands each app what it needs to work with the others: Reel and SABnzbd share the media folders and categories without any setup.

## The apps

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/apps-dark.webp"><img src="docs/images/apps.webp" alt="Drift, Harbour, Lighthouse and Reel, with Compass as the local AI behind them"></picture>

| App | What it is |
| --- | --- |
| [Drift](https://github.com/jessevl/drift) | Files, photos, pages, tasks, whiteboards and databases. [Drift for Android](https://github.com/jessevl/drift-mobile) backs up your phone's photos. |
| [Harbour](https://github.com/jessevl/harbour) | Mail, calendar and contacts for a household. |
| [Lighthouse](https://github.com/jessevl/lighthouse) | Feeds, books, podcasts and videos. |
| [Reel](https://github.com/jessevl/reel) | Films and series. |
| [Compass](https://github.com/jessevl/compass) | Local AI for the other apps. |
| [Frameer](https://github.com/jessevl/frameer) | The interface kit they all share. |

## Quick start

You need a machine with Ubuntu 24.04 or 26.04, or Debian 12 or 13 (amd64 or arm64), and root access. On the server, as root:

```sh
curl -fsSL https://raw.githubusercontent.com/jessevl/yard/main/install/install.sh | sh
```

The script installs Docker if it is missing, starts Yard and prints its address, its certificate fingerprint and a one-time setup code. Open the address, enter the code, and Yard walks you through your account, disks, backups and apps.

> [!IMPORTANT]
> Yard runs as root on the server it manages. Read [SECURITY.md](SECURITY.md) before you install it.

## How it works

Yard is one container on the box it manages. It runs host commands through one audited gateway, from an allowlist and never through a shell. Apps stay plain Docker Compose projects under `/srv/yard/apps`, and a Caddy container serves their names.

The backend is Go with PocketBase, in one static binary. The frontend is React and TypeScript on Frameer. Backups use [restic](https://restic.net). The [architecture](docs/architecture.md) has the details.

## Documentation

- [Overview](docs/product.md): what Yard does, setup and recovery
- [Sign-in](docs/sign-in.md): at home, over Tailscale and from the internet
- [Configuration](docs/configuration.md): the install script and the container
- [Architecture](docs/architecture.md): how it is built, and why
- [API](docs/api/README.md): every endpoint and realtime topic
- [Known issues](docs/known-issues.md): faults you can run into

## Contributing

Run `make check` before every commit. Read [CONTRIBUTING.md](CONTRIBUTING.md) to get started, or [AGENTS.md](AGENTS.md) if you work with a coding agent.

## License

[AGPL-3.0](LICENSE). Other people's work is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Report security issues privately through GitHub's *Report a vulnerability* ([SECURITY.md](SECURITY.md)).
