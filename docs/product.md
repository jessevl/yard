# Yard: what it is and how to use it

Yard runs one home server from the browser. You install it on an Ubuntu or Debian box, and from then on you add apps, set up disks and shares, add the people in your household, schedule backups and keep the system updated from one page. This guide is for people who consider running Yard or have just installed it. How it is built is in [architecture.md](architecture.md).

It suits a household with one server, such as a mini PC, an old desktop or a small NAS box, where one or two admins run the box and everyone else opens the shares and the apps. You should be comfortable installing Ubuntu and pasting one command, but you do not need to know compose files, `fstab`, Samba configuration or restic.

## What you need

- A machine with **Ubuntu 24.04 or 26.04**, or **Debian 12 or 13**, on amd64 or arm64.
- Root access for the install (`sudo -i`) and a browser on the same network.

Yard is **root on the server it runs on**: it is a privileged container. Protect the admin accounts accordingly. Yard requires two-step sign-in for them.

## Install

On the server, as root:

```
curl -fsSL https://raw.githubusercontent.com/jessevl/yard/main/install/install.sh | sh
```

The script installs Docker Engine from Docker's apt repository if it is missing (and holds it, because Yard updates Docker itself), starts the `yard` container and waits until it is healthy. It then prints:

- the address, `https://<server-ip>:7443`;
- the fingerprint of Yard's own certificate, to compare with what your browser shows the first time;
- a **setup code**, so nobody else on your network can claim the server first (also in `docker logs yard`).

Everything Yard keeps is in `/srv/yard`. Running the same command again **repairs** Yard: it recreates the container and leaves your data alone. `YARD_VERSION=X.Y.Z` pins a version. `install/uninstall.sh` removes the containers and keeps `/srv/yard` unless you pass `--purge`. Your server, apps, shares and mounts do not need the `yard` container to keep running.

## First run

Open the address, compare the fingerprint, accept the certificate warning and enter the setup code. A short guide follows. Every step except the account can be skipped and done later from **Host > Set up Yard**.

1. **Name and time zone.** The server's name decides its address (`orchard` becomes `orchard.local`).
2. **First admin.** Your name, e-mail, password and an authenticator app.
3. **Disks.** For each disk: keep its files, format it, use it for backups, or leave it alone.
4. **Bring data in.** Copy folders from a disk, such as a USB disk, while setup goes on.
5. **Reaching Yard.** Names on the home network, a certificate authority to trust on your devices, and optionally Tailscale.
6. **Backups.** A first destination, and the **recovery key**. Save it somewhere that is not this server.
7. **Your apps.** Pick Drift, Harbour, Lighthouse or Reel, or skip.

You can also start from a settings backup (see [Recovery](#recovery)).

## The areas of Yard

Everything works at phone width. Ctrl or Cmd+K opens a command palette and `?` lists the keys.

### Overview

The state of the box on one screen: **everything that needs you** (a failed backup, an unhealthy app, a full disk, pending security updates) with a button to the place that fixes it, live CPU, memory, storage and network, your apps, disks and backups, and the activity feed. **Resources** has the history, kept for a year. **Alerts** go out by e-mail, ntfy or webhook, with quiet hours and editable thresholds.

### Apps

An app is a Docker Compose project. Paste or upload a compose file, or fill in a form for a single container. Yard shows **what it found**: containers, ports, folders to create, variables without a value (it can generate secrets) and warnings such as a `latest` tag or a port that is taken. Apps stay plain compose files on disk and work without Yard. An app's page has its logs, a shell, the compose file, settings and history.

Projects that Yard did not start can be **adopted** (nothing restarts) or ignored. The **Docker** pages list containers, images, volumes and networks.

**Updates.** Yard checks the registries daily. Per app you choose to be asked (the default), to apply patch versions automatically, or to turn checks off. An update backs the app up when a destination is set up, recreates its containers and waits until they are healthy. If they stay unhealthy, Yard tries to go back automatically. The update dialog confirms recovery only when History records it for that update. A new major version always has a button of its own, except for the suite apps, which take any newer version. History allows a manual rollback. Private registries work with a saved sign-in.

**Pre-built apps** are a short fixed list that ships inside Yard:

- **Drift** (notes, tasks, files), **Harbour** (mail, calendar, contacts), **Lighthouse** (feeds, books, podcasts) and **Reel** (films and series). Yard sets each app up with your account, so there is no second sign-up.
- **SABnzbd**, the Usenet downloader. Yard writes its first configuration and puts downloads and the library on one disk, so a finished download is moved, not copied. Reel uses the same folders and SABnzbd itself.

Drift can also show folders of the server read-only, without copying them.

### Storage

**Disks** lists every disk with its size, use, temperature and SMART health. Self-tests run on a schedule, and rising error counts raise an alert. A new disk can be formatted or mounted as it is. Erasing a disk that holds data needs a typed confirmation, and Yard first releases RAID arrays and LVM groups left on it by another system. A missing disk never stops the server from booting. A USB backup disk has a safe-eject button.

**What each disk is for.** A disk holds **App data** (databases and settings, which want fast storage), **Files** (media, photos, documents), both, or **Backups**. Yard suggests a use and you decide. If a disk goes missing, the apps that need it stop instead of filling the system disk, and start again when it returns.

**What is where.** Each disk lists what is on it and whether it is backed up, and says what you would lose **if this disk failed**.

**Folders** are named paths on a disk that apps, shares and backups point at. **Usage** shows size per disk, folder and app, and growth.

**Moves** copy a folder in from another disk, move a folder, or move an app's files or data to another disk. Yard shows a plan first (what moves, the space, which apps stop), checks the copy afterwards, and removes the old copy only when you type its name. A move continues while Yard restarts or updates.

**Shares** are SMB shares for Windows, Mac and Linux: who can read or write, guests (off by default), a recycle bin, and Time Machine with a size limit per person. Yard shows the path to copy for each system. SMB1 is never enabled.

### People

One account per person, with an e-mail, a password and a role:

- **Admin:** manages everything and signs in with an authenticator app. An admin can also get a Linux login on the server, with SSH keys and optional sudo. The person who set Yard up is the owner and always stays an admin.
- **Member:** sees only their own account, apps and shares. No login on the server.

**Files access** is set per share: none, read, or read and write. People open shares with their Yard password. **Access** says who may use which app, and with which role in the suite apps, where people sign in with Yard. How that works at home, on Tailscale and from the internet is in [sign-in.md](sign-in.md).

Yard is the source of truth for passwords. If one is changed outside Yard, Yard flags the person instead of overwriting it. Removing a person keeps their files. **Sessions** (with sign-out) and the **Audit log** are here too.

### Backups

Backups are encrypted and store only what changed. You choose where (a local or USB disk, an S3-compatible store, an SFTP server or Azure Blob Storage), what (apps, folders, Yard's settings), when, and how long to keep it.

- Databases are dumped first (Postgres, MySQL, MariaDB, SQLite), or the app is stopped briefly when no dump is possible.
- An app's own files come with its backup, and you can leave them out. Folders an app only uses, such as a media library, are backed up only when you add them.
- A backup of **Yard and host settings** exists by default.
- **Coverage** lists what no backup includes. Destinations are checked every month. A running backup can be stopped, and a failed one is tried again with growing pauses.

**Restore** goes back to a point in time: everything in a backup, one app, Yard's settings, or chosen files, to their place, to another folder or as a download. For Drift the restore point is shown by file name, and chosen files can go straight back into Drift, where nothing is replaced. Pages and task lists come back only with a restore of the whole app.

### Network and access

Every app gets a name that works at home and, with Tailscale, on your tailnet:

- **`<app>.local`** with HTTPS from Yard's own certificate authority, with no router or DNS setup.
- **A home domain.** Give Yard a DNS provider, its credentials and a domain such as `home.example.com`, and every app also answers at `<app>.home.example.com` with a real certificate. The names point at a private address and are never public. The `.local` names can then be switched off.

Two buttons per route decide the rest:

- **The lock** puts Yard's sign-in in front of the app. It is on for a new route, and always on for the suite apps. Take it off for an app whose own clients connect directly.
- **The globe** opens the app to the internet under a public name. Visitors sign in through Yard, for the people you choose in Access, or through the app's own login. Yard gets the certificate and, when it can edit the domain, keeps the DNS record current. You forward port 443 on your router, and also port 80 for a name whose DNS Yard cannot edit.

**Sign in from the internet** is a switch of its own, off by default. It puts Yard's sign-in page, and nothing else of Yard, on a public name with two-step sign-in for everyone.

**Connection** shows interfaces, addresses and open ports, read-only.

### Host

**Updates** lists pending system updates. Install them now, at a time you pick, or nightly. Security updates are automatic by default and never restart the server by themselves. A restart stops your apps in order and starts them again afterwards. Yard updates Docker itself in the same way. Yard's own update shows the release notes and goes back to the previous version if the new one does not start.

**Compass** is an optional AI companion for the suite apps: small models on this server for summaries, search, voice and faces, with nothing leaving the box. It is off until you switch it on. The first start downloads about 4.8 GB of models. It runs on the processor, or on an NVIDIA card (GTX 16, RTX or newer). On Ubuntu, "Set up graphics card" installs the driver and what Docker needs; the server then needs a restart, and Yard leaves the moment to you. On Debian you install these yourself. Each app has its own switch.

The other pages cover name, time and language, hardware, services, logs, power and scheduled restarts. **Terminal** opens a shell on the server as yourself. Yard records that a session opened and closed, never the keystrokes.

## What Yard never does

- **Yard itself is never public.** The one exception is its sign-in page, on a name of its own, when you turn on Sign in from the internet. Yard refuses everything else from a public address.
- **It only writes its own files**, or a block between `# BEGIN yard` and `# END yard` in a shared file such as `/etc/fstab`. It never rewrites your files.
- **Nothing destructive without you.** Formatting a disk, removing a person or deleting an app's data asks you to type what will be lost. Every change is in the audit log.
- **Secrets stay sealed.** Passwords and keys are encrypted in Yard's database, masked when shown and kept out of logs.
- **Uninstalling Yard leaves your apps, shares and mounts working.**

## Recovery

- **The recovery key.** Yard encrypts its secrets with the key in `/srv/yard/secret.key`. The recovery key is the copy you keep elsewhere. Without it, cloud backups and settings backups cannot be read. You can see it again in Backups.
- **A new box.** Install Yard and choose **Restore from a Yard settings backup** in the guide. Enter the recovery key and where the backup is, and pick a restore point. Yard brings back people, disks that are present, shares, routes and app definitions. Apps are not started, because that would create empty data: restore each one from Backups.
- **If a settings restore fails**, Yard undoes it, starts normally and tells you.
- **If Yard is broken**, run the install command again.
- **If an update goes wrong**, Yard tries to roll it back automatically. If an app's rollback fails, open its logs from the update dialog to see what happened.

## Not supported

- An app store or your own entries in the pre-built list. Any other app is a compose file.
- Disk pooling, RAID, ZFS and snapshots. Yard mounts and monitors disks as they are.
- NFS, AFP and iSCSI shares, and virtual machines.
- More than one server per Yard, and hosts other than Ubuntu and Debian.
- A file manager, a photo app or sharing by link. Drift does those, and runs on Yard as an app.
- Upgrading the operating system to its next release, changing network settings, and managing a firewall.
- Tunnels, funnels (Tailscale Funnel, Cloudflare Tunnel, ngrok) or a reverse proxy on another machine in front of Yard. They make internet traffic look as if it comes from your home. Forward ports on the router instead.
- Languages other than English.
