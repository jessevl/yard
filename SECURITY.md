# Security policy

Yard runs as a privileged container on the server it manages, so a vulnerability in Yard can become a vulnerability on the whole server. Please report problems privately and give us time to fix them.

## Supported versions

Only the latest release receives security fixes. Yard updates itself from the latest release (Host > Yard), and the installer pulls the latest image by default.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting: open the repository's **Security** tab and choose **Report a vulnerability**. Please do not open a public issue or pull request for a vulnerability.

Include what you found, the version, how to reproduce it and what an attacker gains. A box you control, an example request or a short script is enough.

## What to expect

- We acknowledge a report within a few days.
- We confirm the problem, work on a fix and keep you informed.
- We release the fix, then publish a GitHub security advisory that credits you unless you prefer not to be named.

Please do not disclose the problem publicly before the fix is released.

## The security model

What Yard trusts, and what it never does:

- **Yard is root on its host.** It trusts its admin accounts completely: an admin can run a shell on the server, so admin sign-in needs a password and a second factor (TOTP), is rate-limited, and every session can be listed and signed out.
- **Three gateways to the host.** Every host command goes through one audited gateway (`internal/hostexec`): an allowlist of absolute binary paths, arguments as an argv slice and never a shell. Every call to the host's D-Bus goes through typed methods only (`internal/sysbus`), and only `internal/hostfs` writes under `/host`.
- **Destructive commands need a typed confirmation.** Formatting a disk, removing a person and similar actions run only with a short-lived confirmation token that the UI obtains after the person types what will be lost.
- **Only Yard's own files.** Yard writes its own files and `# BEGIN yard` … `# END yard` blocks in shared ones (`/etc/fstab`, `/etc/samba/smb.conf`). It never rewrites a file of yours.
- **Yard itself is never public.** It answers from the home network and the tailnet, and refuses any request that arrives from a public address. The one exception is its sign-in page, on a name of its own, when the owner turns on Sign in from the internet: that name serves a fixed list of paths, needs two-step sign-in, and its sessions can do nothing else in Yard. PocketBase's own dashboard is blocked unless `YARD_DEV` or `YARD_ALLOW_ADMIN_UI` is set.
- **Secrets are sealed in Yard's database.** Passwords, keys and tokens are encrypted there (XChaCha20-Poly1305, key in `/srv/yard/secret.key`), masked in API reads and never logged. Some programs need a plain copy to work, in files only root or the app's own user can read: an app's `.env`, Docker's registry sign-ins, the proxy's saved config (DNS provider credentials) and SABnzbd's settings. The sealing protects a copy of the database, not a disk that someone can read as root: the key is on the same disk.
- **Every change is audited:** who, what, when and from where.
- **Supply chain.** Release images are built in CI and signed with cosign (keyless). Dependencies are pinned and at least two weeks old, except security fixes the code reaches.

What Yard does not defend against: someone with root on the host already, or with a valid admin session and second factor. Some internet providers use Tailscale's address range (100.64.0.0/10) for their own customers; behind such a provider, block that range on the server's internet side, or other customers can count as tailnet visitors. A public route exposes the app behind it to the internet, guarded by Yard's sign-in or by the app's own login.

The details are in [docs/architecture.md](docs/architecture.md#security-model).

## Verifying an image

Yard does not check the signature itself. To check one by hand, take the digest from `docker buildx imagetools inspect ghcr.io/jessevl/yard:X.Y.Z` and run:

```sh
cosign verify ghcr.io/jessevl/yard@sha256:<digest> \
  --certificate-identity-regexp '^https://github.com/jessevl/yard/\.github/workflows/release\.yml@refs/heads/main$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```
