# Third-party notices

Yard is licensed under the AGPL-3.0 ([LICENSE](LICENSE)). The images it publishes also contain the following programs, unmodified and run as separate programs. Go modules and npm packages are not listed one by one: each carries its own licence, and the exact versions are in `backend/go.mod` and `frontend/package-lock.json`.

## In `ghcr.io/jessevl/yard`

| Program | Source | Licence |
| --- | --- | --- |
| Docker CLI | https://github.com/docker/cli | Apache-2.0 |
| Docker Compose | https://github.com/docker/compose | Apache-2.0 |
| restic | https://github.com/restic/restic | BSD-2-Clause |
| Debian base image and its packages | https://www.debian.org | Each package's licence is in `/usr/share/doc/<package>/copyright` in the image |

The versions and their checksums are in the [Dockerfile](Dockerfile).

## In `ghcr.io/jessevl/yard-proxy`

| Program | Source | Licence |
| --- | --- | --- |
| Caddy | https://github.com/caddyserver/caddy | Apache-2.0 |
| DNS provider modules | https://github.com/caddy-dns, listed in [proxy/Dockerfile](proxy/Dockerfile) | The licence in each module's repository |

## Fonts

Geist and Geist Mono, copyright The Geist Project Authors (https://github.com/vercel/geist-font), under the SIL Open Font License 1.1, from the npm packages `@fontsource-variable/geist` and `@fontsource-variable/geist-mono`.

## Photos in the screenshots

The sample photos in `docs/` come from [Unsplash](https://unsplash.com/license) through Lorem Picsum.

## Frameer

`frontend/frameer` is a git submodule with the UI kit that Yard shares with the suite's apps. Its licence is in its own repository, https://github.com/jessevl/frameer.
