# Changelog

Notes for every version are on [GitHub Releases](https://github.com/jessevl/yard/releases).

## 0.7.0

- **Check now** for Compass, in Host › Compass: look for a new release at once instead of waiting for the daily check.
- **A check that fails** says so instead of "Up to date", keeps what the last good check found, and is tried again after an hour.
- **Compass 0.7.0:** the editor's note on Lighthouse's Today page, for servers with a graphics card. Yard moves Compass to it when Yard itself is updated.

## 0.6.0

- **Graphics cards:** Yard sets an NVIDIA card up for Compass: it installs the driver and Docker's part, asks for one restart, and moves Compass to the card after it. Without a working card, Compass stays on the processor.
- **Card readings:** load, memory, temperature and power use of the card, in Resources and on the Compass page.
- **Compass 0.6.0:** stories read aloud in more natural voices, now in Dutch too, and an image of less than half the size.
- **Compass's download** shows how far it is, how fast it goes and the time left. The Compass you have keeps answering until the new one is here.

## 0.5.9

- **Virtual servers:** a floppy drive, a CD image or a cloud-init drive no longer counts as a disk. Before, Yard then kept the system disk for app data only, and Reel could not be installed.
- **Two servers on one network:** when another server already answers `drift.local`, the app gets `drift-<server name>.local`. An app without an address says so, instead of linking to the other server.
- **First-run guide:** the system disk takes files while no other disk does, Continue on "Reaching Yard" sets the local name up, your name and e-mail are asked once, and an app that can't be installed no longer holds back the others.
- **Setup texts** say that you sign in to the apps with your Yard account.
- `uninstall.sh --purge` also removes the apps whose files it deletes.

## 0.5.8 - first public release

- **Apps** from Docker Compose files or a form for one container, with logs, a shell, and Docker pages for containers, images, volumes and networks.
- **App updates** with a backup first, a health check, and an automatic rollback when the app does not come up.
- **Pre-built apps:** Drift, Harbour, Lighthouse, Reel and SABnzbd, set up by Yard.
- **Disks** with SMART health, safe formatting and mounting, and a use per disk: App data, Files or Backups.
- **Folders and SMB shares** for Windows, Mac and Linux, with Time Machine.
- **Moves** of folders and app data between disks, planned first and checked after.
- **People** with one account for Yard, the shares and the suite apps, and an access matrix per app.
- **Encrypted backups** to a disk, S3-compatible storage, SFTP or Azure Blob Storage, with a restore of one app, chosen files or everything.
- **Recovery** of a whole server on new hardware from a settings backup and a recovery key.
- **Names with HTTPS** for every app: `.local` at home, your own domain, and Tailscale.
- **Public routes** with certificates and DNS records kept current, and an optional sign-in page on the internet with two-step sign-in.
- **Host care:** system and Docker updates, automatic security updates, clean restarts, services, logs and a terminal.
- **Monitoring** with a year of history, and alerts by e-mail, ntfy or webhook.
- **Compass,** an optional local AI companion for the suite apps.
- **An audit log** of every change.
