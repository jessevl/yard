# Signing in across the suite

How people get into Yard and the suite apps (Drift, Harbour, Lighthouse and Reel) when Yard runs them, from every place they can be. The exact contracts are [api/suite-accounts.md](api/suite-accounts.md) (apps) and [api/network.md](api/network.md) (proxy and the gate).

## One path, three places

Every sign-in to a suite app takes the same path, whether you are at home, on Tailscale or on the internet:

1. The app shows **Continue with Yard**. Under Yard no app has password sign-in, for anyone, the owner included.
2. The browser goes to Yard's `/authorize` page. If you are not signed in to Yard yet, Yard asks for your name, password and, if you have it, your two-step code.
3. Yard checks the Access matrix. If you have that app, Yard sends the browser back to the app with a signed token: it lasts two minutes, works once, and only Yard and that one app can make or check it.
4. The app checks the token and starts its own session.

Where you are changes only three things around that path:

| | At home | On Tailscale | From the internet (gate on) |
| --- | --- | --- | --- |
| Address you open | the app's home name (`drift.local`) | the app's tailnet name | the app's public name (`files.example.net`) |
| Where Yard's sign-in is | Yard's home name | Yard's tailnet name | the public sign-in name (`signin.example.net`), the only part of Yard on the internet |
| Before the app loads | nothing | nothing | Yard's **gate**: sign in to Yard first, then a cookie for that app's name lets the browser through |
| Two-step code | admins always; members if they turned it on | same as home | **everyone**, members too |
| What the Yard session may do | everything the person may do in Yard | same as home | only open apps: pass the gate and sign in to apps. Nothing else of Yard. |

So from the internet you sign in to Yard once, with password and two-step code, on the sign-in name. The gate and each app's Continue with Yard then go through without asking again. On a public name an app may go on to Yard by itself (once per tab), so there is nothing to click.

## The gate, step by step

With **Sign in from the internet** off (the default), no suite app can be made public at all. With it on, every public suite name has the gate in front of it, for every client, home addresses included. The gate goes by name, not by client address, so a tunnel or CGNAT can't make internet traffic look like home.

First visit from outside, for example Drift on a phone over 4G:

1. `GET https://files.example.net/`. The proxy asks Yard (`/api/yard/auth/verify`) whether the browser holds a gate cookie for this name. It doesn't, so Yard redirects to `https://signin.example.net/forward-auth?rd=…`.
2. On the sign-in name: name, password and two-step code. Yard checks that the person has two-step and that the Access matrix gives them Drift.
3. Yard hands back a one-time code, which works for one minute and only for `files.example.net`. The code is tied to the browser that began the sign-in (a state cookie set when it was sent to the sign-in name), so a link someone else made does nothing. The browser takes it to `https://files.example.net/.yard/auth/callback?code=…`, and Yard swaps it for a cookie on that name only (`yard_fa`, HttpOnly, Secure).
4. Drift loads. Its sign-in sends the browser to `/authorize` on the sign-in name, where the person is already signed in, so the token comes back at once. Drift starts its session.

A public app that is not one of the suite's (say a wiki) can have Yard's sign-in in front too, like an access list in front of a proxy host: the same steps, but step 2 admits admins and the members the Access matrix ticks for that app (a column of its own, "Can open"); anyone else gets a page saying the app is not theirs.

Opening Harbour next takes two redirects and no typing. The gate rechecks the Yard session and the Access matrix on **every request**, with no cache. So any of these closes every app at once:

- signing out on the sign-in page;
- ending the session in Yard's Sessions list;
- changing the password;
- removing the app's tick in the matrix (that app only);
- turning the gate off (a public app that is not one of the suite's and has Yard's sign-in in front stays guarded: its visitors are sent to a name the internet cannot reach).

A stranger on the internet reaches only:

- The sign-in name's fixed allowlist of pages and calls; everything else there answers `404`, in the proxy and again in Yard.
- The gate's redirect, on every public app name.
- The "keyed doors" below, when the owner turned them on for an app.

## Links, sync and Cast: keyed doors

A share link, a phone's calendar sync or a TV playing a Cast stream can't sign in through a browser. Each carries its own key instead:

- a share link: a long random link;
- calendar, contacts and file sync: a device password;
- Cast: a signed stream address that expires.

By default these work at home and over Tailscale only. "Home" means the private, loopback and link-local ranges and the IPv6 prefixes on-link on the box's own LAN, so a browser at home that prefers IPv6 counts as home.

Per suite app, the owner can switch on **Let share links, sync and Cast through** (off by default). Then only that app's listed paths, which come from Yard's suite catalogue and can't be typed in, skip the gate, and the app checks the key itself. Examples are Harbour's `/s/*` and `/dav/*` and Reel's `/stream/*`. Database admin paths stay refused on public names either way.

## Other ways in

| Way in | Who | From where | Notes |
| --- | --- | --- | --- |
| Yard itself (`https://<yard>.local`) | admins (password + two-step), members (password, two-step optional) | home and Tailscale only | Members see only Your account, their apps and their shares. Two-step enrolment, password changes and resets are refused on the sign-in name and from any public address. |
| Yard's first run | whoever holds the setup code from the install output | home and Tailscale | Makes the first admin, who becomes the owner. |
| An app's first run under Yard | Yard | loopback | Yard claims the app with a one-time link and makes the owner, with no password. People and roles are pushed after that. |
| Database admin (PocketBase superuser, `/_/`) | the owner, after switching **Database admin** on in Yard | home and Tailscale only | A separate account, `dbadmin@<app>.yard.local`, with its own password that Yard shows once and never stores. It exists only while the switch is on. |
| Device passwords (DAV, WebDAV) | each person, made in the app | home and Tailscale; internet only through keyed doors | Removing the app's tick ends them. |
| Other apps behind forward auth (non-suite routes) | admins | where the route allows | At home through Yard's own name. A public one goes through the public sign-in name like a suite app (password and two-step) and lets in admins and the members ticked in People › Access. If the gate is turned off it stays guarded and the internet reaches nothing. |

## When Yard is down

Nobody can start a new app session, from anywhere. Sessions already open keep working until they end. From the internet even those stop, because the gate can't answer. Recovery is from the host: Yard's own recovery for Yard, and `<APP>_RESET_ADMIN_PASSWORD` for an app's database admin.

## Standalone apps

An app that runs without Yard keeps its own accounts: password sign-in, an owner who is also its superuser, and a one-time setup link printed at first start. Nothing in this document applies to it.
