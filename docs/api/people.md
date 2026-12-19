# People API

A person is a Yard record first ([suite-accounts.md](suite-accounts.md)). Linux is involved only when needed: a hidden share account for Samba when the person has a share, and a real login user for admins who are given one. Code: `backend/internal/accounts`. UI: People and Your account.

Every `/api/yard/people` endpoint needs a signed-in admin (`Authorization: <token>`; `401` without one, `403` for anyone else). What a member reaches is [Your account](#your-account-every-signed-in-person) below, and `POST /api/yard/me/password`. Errors use PocketBase's shape; a failure that stopped halfway carries the steps that ran in `data.steps` (`[{"system": "linux", "ok": true}, {"system": "samba", "ok": false, "error": "…"}]`).

**The three kinds of account a person can have.**

| What | When it exists | Name | Notes |
|---|---|---|---|
| Yard record | always | `linuxName` (the sign-in name) | e-mail (required, unique, case-insensitive), role `admin` or `member`, password (bcrypt), two-step. The first admin is the owner. |
| Share account (Samba) | the person has access to at least one share | `yp-<name>` | System user, uid 60600 to 60999, shell `/usr/sbin/nologin`, no home, password locked for PAM (never set). Its Samba password is the person's Yard password. Hidden: never listed as a person or under `found`, never adopted or changed by the people code (`isShareAccount`: the `yp-` prefix and the reserved uid range). |
| Linux login | an admin has "Linux login" shell or sudo; also the owner | `linuxName` | A real user with a home and `/bin/bash`, SSH keys and optional sudo. A member can never have one (`400`). |

**Why uid 60600 to 60999.** Above `UID_MAX` (60000), so `useradd` never picks it itself and it is not a "human" uid (`isHuman` is 1000 to 59999: the account counts under `systemHidden`, like `yardshare`). Inside the gap systemd leaves free (60514 to 61183). Names start with `yp-`, and new people can't be called that (names are at most 29 characters so `yp-<name>` fits Linux's 32).

**Hidden and untouchable.** Only Linux users with a uid from 1000 to 59999 are people to adopt. Everything below 1000, `nobody`, the share accounts and any other system account is counted (`systemHidden`) and never listed, adopted, changed or removed.

**Share accounts follow shares.** The first share given to a person makes the account (`useradd -M -s /usr/sbin/nologin -U -c <name> --uid <n> yp-<name>`) and a Samba user. When the last share is taken away the Samba user is turned off (`smbpasswd -d yp-<name>`); giving a share back turns it on (`smbpasswd -e`). Yard does **not** remove the system account: `userdel` is destructive and needs a typed confirmation, and losing a share is not a moment to ask for one. The leftover account is locked, has no login shell or home and owns no files (every share file belongs to `yardshare`). Removing the person removes their Samba user (`pdbedit -x`) and leaves the account; adding the same name later reuses it. Samba and the share accounts are applied before every apply of the shares (`SyncShareAccounts`), so a share saved on the Shares page needs no extra step.

**Passwords.** Samba's password is the person's Yard password, set from the plaintext of the request that sets it (`smbpasswd -s -a`, on stdin). A share given later (PATCH, or the Shares page) has no plaintext: the account is made at once, `samba` is `pending`, and the Samba password is set at the person's next sign-in to Yard or when an admin sets their password (`smbPending`). The same for a Linux login switched on later (`loginPending`). Passwords never appear in argv, logs or audit records.

**Samba.** If Samba is not installed, giving the first share or changing a password of someone with shares runs `apt-get install -y --no-install-recommends samba` first.

## Person

```json
{ "id": "…", "linuxName": "sam", "name": "Sam", "email": "sam@example.com", "role": "member", "owner": false,
  "login": "none", "loginPending": false, "shareUser": "yp-sam", "uid": 0,
  "sudo": false, "ssh": false, "sshKeys": [], "totp": false, "note": "", "adopted": false,
  "flags": [ { "code": "password", "message": "…" } ],
  "samba": "ok", "lastSeen": "2026-10-28T09:00:00Z", "you": false,
  "shares": [ { "id": "…", "name": "Media", "level": "write" } ], "home": "/home/anna", "homeChangedAt": "2026-10-30T08:15:00Z" }
```

- `role`: `admin` or `member`. `owner` marks the first admin (setup creates them): always an admin, never removed, keeps their Linux login.
- `login`: `none`, `shell` or `sudo`, admins only. `uid`, `home`, `homeChangedAt` only for people with a Linux user.
- `shareUser`: the Samba user that opens their shares (`yp-<name>`, or the person's own name for an adopted Linux user); `""` before they have a share. People never type it: Yard's own `/etc/samba/yard.usermap` (included from yard.conf by `username map`, written with it) maps their Yard name to `yp-<name>` (`yp-anna = anna`), so on Windows and Mac they sign in with `<name>`. The file lists only hidden accounts whose Samba user works, is rewritten with yard.conf and emptied when none is left.
- `samba`: `ok`, `pending` (waits for the next sign-in or password), `missing`, `changed` (set outside Yard), `none` (no share) or `off` (Samba not installed).
- `flags`: `missing` (the Linux user is gone), `uid`, `shell` (an account without a login got a login shell), `password`, `samba`, `samba-missing`, `sudo`, `partial`, `restored`. The Linux flags only apply to people with a Linux user.
- `shares` lists what the person can open (the `share_access` rows the Shares page also writes).
- `lastSeen` is the last use of a Yard session.

## GET /api/yard/people

Compares every person with the host (a scan: new flags are stored, audited as `people.outside_change` and shown in the activity feed once), then returns

```json
{ "people": [ … ],
  "found": [ { "linuxName": "kim", "name": "Kim", "uid": 1004, "shell": "/bin/bash", "home": "/home/kim", "canLogIn": true } ],
  "systemHidden": 32 }
```

`found` are human Linux users Yard doesn't manage yet; they can be adopted. Yard also scans nightly.

## POST /api/yard/people/scan

Same response as the list, forced.

## POST /api/yard/people

Body `{"linuxName": "sam", "name": "Sam", "email": "sam@example.com", "role": "member", "password": "…", "note": "", "login": "none", "sshKeys": [], "shares": {"<shareId>": "read"}}`.

- `linuxName` follows Linux rules (`^[a-z_][a-z0-9_-]{0,28}$` for new people, no reserved or system names, not starting `yp-`).
- `email`: one valid address, lower-cased, unique among people (`409` otherwise).
- `role`: `admin` or `member`.
- `login` (`none` default, `shell`, `sudo`) and `sshKeys` are for admins only; a member with either answers `400`. An admin with a login runs `useradd -m -s /bin/bash -U -c <name> --uid <n> <name>`, `chpasswd`, `usermod -aG sudo` for sudo and writes the keys. With `login: none` no Linux user is made.
- `shares`: share id to `read`, `write` or `none`, saved in the same request; with at least one the share account is made and its Samba password set from `password`.
- `password`: 10 to 72 characters, no line breaks.
- After a person is made, removed or given a password the shares are applied at once (the 60 s loop stays as the safety net).

`201`:

```json
{ "person": { … }, "totpSecret": "BASE32…", "otpauthUrl": "otpauth://totp/…", "warnings": [] }
```

`totpSecret` and `otpauthUrl` come back for admins only, once: their authenticator. `warnings` lists steps that worked partly (sudo or keys that could not be set, Samba waiting, the share account that could not be made).

Errors: `400` bad name, role, e-mail, password, key or login for a member; `409` the name is a person already, a Linux user of that name exists (adopt it instead) or the e-mail is taken; `502` a step failed (the message says which and what is left behind).

## POST /api/yard/people/adopt

Same body. Takes an existing human Linux user as a person: no `useradd`; the Linux password is set from `password`. The Linux user also serves the person's shares (`shareUser` is its name, no `yp-` account). A member (or an admin with `login: none`) gets the login shell turned off (`usermod -s /usr/sbin/nologin`); an admin with a login gets `/bin/bash` when the user has a home. `404` when the user doesn't exist or is a system account.

## PATCH /api/yard/people/{id}

Any of `{"name", "note", "email", "role", "login", "sshEnabled", "sshKeys", "shares"}`. Returns the person; when the change made a member an admin it also carries `totpSecret` and `otpauthUrl`, once.

- `email`: as above.
- `role`: `member` to `admin` makes an authenticator (returned once); `admin` to `member` first ends the Linux login. The owner stays an admin and nobody changes their own role (`409`).
- `login`: `none`, `shell` or `sudo` (admins only, `400` otherwise). The first login makes the Linux user; its password is `loginPending` until the next sign-in or password reset. `none` sets the shell to nologin, drops sudo and empties the keys block but keeps the user (no `userdel`). The owner can't go to `none` (`409`).
- `shares`: replaces the person's access (id to `read`, `write` or `none`); the share account and Samba user follow (see above).
- Keys are written into a `# BEGIN yard` … `# END yard` block of `~/.ssh/authorized_keys` (directory 700, file 600, owned by the person); keys outside the block are never touched. `sshEnabled: false` empties the block but keeps the keys in Yard. Only plain `type key comment` lines are accepted, at most 20 per person; they need a login (`400`).
- Turning sudo off rewrites the person's supplementary groups without `sudo` (`usermod -G`).
- Not done: restricting who may SSH in (a `yard-ssh` group and an `AllowGroups` drop-in). It needs `groupadd` and `sshd -t`, which are not on the allowlist. Yard manages keys only.

## POST /api/yard/people/{id}/password

Body `{"password": "…"}`. An admin sets someone's password on every account the person has: Linux login (if any), Samba (if they have or had a share) and Yard. The person is signed out of Yard everywhere (unless it is you). `200 {"ok": true}`; `502` with `data.steps` when a step failed.

## POST /api/yard/people/{id}/totp

A new authenticator seed for an admin, or for a member who has two-step on (lost phone). Signs them out everywhere. Returns `{"totpSecret", "otpauthUrl"}`.

## POST /api/yard/people/{id}/accept

Takes what a scan flagged as the new normal (`password`, `samba`, `uid`, `sudo`) or puts it right (`shell`: back to nologin), and clears the flags. `409` for `missing`, `samba-missing` and `partial`, which need the password set again (or the person removed).

## POST /api/yard/people/{id}/remove

Body `{"confirm": "sam", "moveHomeTo": "/srv/archive", "apps": {"drift": "keep"}}`. `apps` says per installed suite app whether the person's things there are kept (default) or deleted (`"delete"`); Yard then sends `DELETE /api/suite/people/{id}?data=…` to every installed app in the background ([suite-accounts.md](suite-accounts.md)). `confirm` must be the person's sign-in name (the admin typed it). For a person with a Linux user, Yard then issues a one-time token for exactly `userdel sam` (never `-r`); a member has no Linux user, so nothing is deleted on the host. Files are kept: the home directory stays, or with `moveHomeTo` (a folder under `/srv`, `/mnt`, `/media` or `/home`, on the same disk) it is renamed to `<folder>/<name>`. The Samba user (`pdbedit -x -u`), the sessions, the share access, the per-app roles and the record go; the hidden share account stays (see above).

Response `200 {"filesAt": "/srv/archive/anna", "warnings": []}`. `409` for yourself, the owner and the last admin; `400` for a wrong confirmation or a bad folder; `404` unknown person. A removed person's uid is never handed out again: new Linux users get an explicit `--uid` above the highest uid seen (`uid-high` in Yard's data folder, `/etc/passwd`, the records), within `UID_MIN..UID_MAX` of `/etc/login.defs`.

## Your account (every signed-in person)

Admin or member, `RequireUser`; they only read and change the caller's own record (the id comes from the session, never from the request).

- `GET /api/yard/account` returns `{"id", "name", "signInName", "email", "role", "owner", "twoStep", "login"}`.
- `PATCH /api/yard/account` takes `{"name", "email", "currentPassword", "newPassword"}`. A new password needs the current one (`400` when wrong; limited to 5 attempts a minute) and goes to every account the person has, like an admin's reset, without ending the caller's session. Role, Linux login and shares can't be changed here. `409` when the e-mail is taken. PocketBase ends every token of an account when its password or e-mail changes, so the answer then carries `"token"`, a new one for the same session, which the browser keeps.
- `POST /api/yard/account/two-step` starts two-step sign-in for a member: `{"totpSecret", "otpauthUrl"}`, kept pending. `POST /api/yard/account/two-step/confirm` with `{"code"}` turns it on when the code from the new key matches (`400` otherwise). `DELETE /api/yard/account/two-step` with `{"password", "code"}` turns it off. Admins always have two-step and can't turn it off (`403`).
- `GET /api/yard/account/shares` returns `{"shares": [{"name", "level", "windows": "\\\\host\\Name", "mac": "smb://host.local/Name"}], "username": "sam", "samba": "ok"}`: what to type, the user name to sign in with (their Yard name) and whether its password is set yet (`pending`).
- The app list for the switcher is `GET /api/yard/suite/apps`.

## POST /api/yard/me/password

The one endpoint without a session, for the minimal page at `/password`. Body `{"name": "sam", "currentPassword": "…", "newPassword": "…", "code": "123456"}`; `code` (TOTP) is required for anyone with an authenticator (every admin).

- Only from the home network, the tailnet or the box itself.
- Limited to 5 attempts a minute per address and per name (`429`).
- Every failure answers `400 "Name, password or code is wrong."`, and is audited as `people.password_failed`.
- Sets every account the person has and signs the person out of Yard everywhere. `200 {"ok": true}`.

## Audit actions

`people.create`, `people.adopt`, `people.update`, `people.password`, `people.totp_reset`, `people.accept`, `people.remove`, `people.files` (the share account followed a change of shares), `people.outside_change`, `people.password_failed`, `account.update`, `account.two_step_on`, `account.two_step_off`, plus the host records for every command and file write (`host.run`, `host.file.*`).

## Host commands

`useradd`, `usermod`, `chpasswd`, `smbpasswd` (`-s -a` to set a password, `-d` and `-e` to turn a Samba user off and on), `pdbedit` (`-L -v`, `-x -u`), `apt-get` (Samba) and `userdel` (destructive: only for a person who has a Linux user, after the typed name).

## Per-app roles (the access matrix)

`person_apps` `{person, app, role}` (migration 042): `person` is a relation to `users` (cascade on delete), `app` the suite app id (`drift`, `harbour`, `lighthouse`, `reel`), `role` `owner`, `admin` or `member`; unique per person and app, no API rules (Yard's endpoints only). It holds the choices of the access matrix ([suite-accounts.md](suite-accounts.md)). It is a relation table, not a JSON field on the person: removing a person removes their rows, and the matrix and the push to each app can query by app.

## For the shares package

`accounts.PeopleSource.ListPeople(ctx)` returns `[]PersonSamba{ID, LinuxName, Name, Role, UID, SambaName, Samba}` for everyone Yard manages. Samba's `valid users`, `read list` and `write list` use `SambaName` (the share account). Only `ok` and `changed` people can open shares. The shares package also calls `SyncShareAccounts(ctx, actor)` before every apply.
