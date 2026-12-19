# Known issues

Faults a user can run into. Remove an entry when it is fixed. What Yard does not aim to do is under [Not supported](product.md#not-supported).

## Apps

- After an update that Yard finishes at start-up, because it was stopped in the middle, the app's History has no row for it. The activity feed and the audit log do.
- If you start a container by hand while Yard is down, and Yard was stopped while it recreated that same (stopped) app, Yard stops the container again at its next start.
- "Make a new key" for SABnzbd is refused while Reel is installed, because Yard cannot hand Reel the new key.

## Storage

- When a data disk is the place for all app data, an app cannot move back to the system disk, and the disk keeps that role until all apps are removed. Move an app to a third disk instead.
- On a large USB disk, the Bring data in step of the first-run guide takes long before it shows sizes: it reads each folder once to measure it.
- After moving a folder that an app uses, a file the app deleted during the move can still be in the new place.

## People and shares

- A share given to an existing person opens only after their next sign-in to Yard, or after an admin sets their password. Yard does not store passwords, so it cannot set the Samba password earlier. The person's panel says so.
- When a person loses their last share, their hidden system account (`yp-<name>`) stays on the server. It has no login and does nothing, but there is no screen to remove it.

## Network

- Some internet providers use Tailscale's address range (100.64.0.0/10) for their own customers. With such a provider, other customers can count as tailnet visitors.

## Backups

- If an Azure account moves blobs to the Archive tier, restores and checks fail with restic's own message. Keep backups in the Hot, Cool or Cold tier.
- If an Azure container is deleted after the destination was saved, a run takes minutes before it fails.
- A file that goes back into Drift is a new item: share links, comments, tags and album membership of the old one do not return, and its modified date is the date of the restore.

## Compass

- Yard sets up a graphics card on Ubuntu only, and does not replace an NVIDIA driver that was installed another way. Host > Compass says what to do by hand.
- With a driver that was installed for a self-built kernel, or without Ubuntu's "restricted" package source, the setup finds no driver and says so.
- The models are stored on the system disk. You cannot choose another disk.
- An app that was stopped while Compass or its switch changed is brought up to date up to ten minutes after it starts again.
- An app whose compose file writes its networks in flow style or with anchors, or sets `network_mode`, cannot be connected. Host > Compass says so under the app.
