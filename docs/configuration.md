# Configuration

Yard needs no configuration file. These environment variables matter:

| Variable | Where | What it does |
| --- | --- | --- |
| `YARD_VERSION` | install script | Pins the image tag on `ghcr.io/jessevl/yard` (default `latest`). An existing install keeps the image it runs. |
| `YARD_IMAGE` | install script | Runs this image instead, for example one you built with `make docker-build`. |
| `YARD_PULL=0` | install script | Does not pull; the image must already be on the box. |
| `YARD_HTTPS_ADDR` | container | The listener with Yard's own certificate for first run and recovery (default `:7443`; empty turns it off). |
| `YARD_HTTP_ADDR` | container | The plain HTTP listener for the proxy (default `127.0.0.1:7080`, loopback only). |
| `YARD_ALLOW_ADMIN_UI` | container | Opens PocketBase's dashboard at `/_/`. Leave it off: that dashboard has no second factor, and Yard is root on the server. |

The container's run configuration is stored in its labels, so a repair or self-update keeps it. Developer-only variables (`YARD_HOST`, `YARD_DEV`, `YARD_DEV_IMAGES`, `YARD_SUITE_REGISTRY`) are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## The install script

The script installs Docker Engine from Docker's apt repository if it is missing and holds it, so apt does not update it behind Yard's back. It starts the `yard` container and waits until it is healthy. The setup code it prints is also in `docker logs yard`, and it keeps others on the network from claiming the server first.

Yard keeps everything in `/srv/yard`. Running the same command again repairs Yard: it recreates the container and leaves the data alone. [install/uninstall.sh](../install/uninstall.sh) removes the containers and keeps `/srv/yard` unless given `--purge`. [deploy/docker-compose.yml](../deploy/docker-compose.yml) is the same container as a compose file.
