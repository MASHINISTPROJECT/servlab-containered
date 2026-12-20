# ServLab Containered

Version: `0.4.2`

The 0.4.2 source archive packages the Vue 3 + Vite frontend migration while preserving the dashboard functionality and system metrics in `GET /api/version`.

A self-hosted web panel for managing Podman containers. The Vue frontend is embedded in the Go binary, with overview, full container controls, shell/command console, container filesystem manager, image, volume, and network management views. Selecting a container opens a dedicated workspace in the main navigation, with separate Overview, Console, Files, Network, Logs, and Inspect pages. The interactive console uses an in-browser terminal emulator so ANSI control sequences, cursor queries, and special keys are handled correctly. Version 0.3.2 adds guarded container environment-variable editing: review a masked diff, confirm the recreate, retain a Podman commit of the writable layer, and roll back to the previous container configuration when needed. Version 0.3.3 streams per-container CPU and memory metrics to the Overview page over an authenticated WebSocket, with automatic reconnect while the selected container is running. Version 0.3.4 adds authenticated Docker Hub repository search to the image-pull dialog, including official-image badges, descriptions, stars, pull counts, pagination, and direct selection into the existing pull flow. Search results are fetched server-side, validated and briefly cached; Docker Hub credentials are not required for public repositories. Version 0.3.5 adds a dedicated Registry tab for browsing Docker Hub and public GitHub Container Registry (GHCR) images. Docker Hub supports global repository search; GHCR packages are browsed by GitHub username or organization, with public tags available for pull. GHCR has no global image search, and private packages are not included. Version 0.3.6 adds Russian and English interface localization, a persistent language switch, localized dates and numbers, and browser-language detection for the initial choice. Version 0.4.0 adds empty-file creation to the container file manager, sets a terminal type so clear-screen commands work in interactive shells, and supports running shell/one-shot commands as root for operations such as package-manager updates. Version 0.4.1 adds system uptime and CPU, memory, and root-filesystem usage to `GET /api/version`, and streams directory archives in the file manager.

## Requirements

- Go 1.22 or newer
- Podman with its API socket enabled and accessible to the user running the app

## Run locally

```sh
export PODMAN_SOCKET="$XDG_RUNTIME_DIR/podman/podman.sock" # rootless example
# Or use /run/podman/podman.sock for a rootful Podman service.
make run # uses ./servlab.db while running via go run
```

The server binds to `0.0.0.0:8080` by default, so it is reachable on the host's network interfaces. On first launch, open the dashboard and complete setup by entering an API token of at least 24 characters and an optional project name. The first successful setup submission saves the token and project name in SQLite; later launches reuse them. Setup is available remotely and can succeed only once, so restrict inbound access with a firewall or trusted reverse proxy until setup is complete. If no project name is supplied, the dashboard uses `servlab`. `SERVLAB_TOKEN` can still be set to supply or rotate a token directly; that value is saved to SQLite. The database file is owner-readable/writable only (`0600`). Provide the token as `Authorization: Bearer <token>` for protected API requests and use HTTPS when exposing the panel beyond a trusted network.

Configuration (flags override environment variables):

| Flag | Environment | Default |
| --- | --- | --- |
| `-addr` | `SERVLAB_ADDR` | `0.0.0.0` |
| `-port` | `SERVLAB_PORT` | `8080` |
| `-podman-socket` | `PODMAN_SOCKET` | `$XDG_RUNTIME_DIR/podman/podman.sock`, otherwise `/run/podman/podman.sock` |
| `-db` | `SERVLAB_DB_PATH` | `servlab.db` beside the executable |
| — | `SERVLAB_TOKEN` | Optional token override saved to SQLite; otherwise the first-run setup page asks you to choose one |

## Build

`VERSION` sets the same version in the embedded frontend and Go backend. The backend also exposes it at `GET /api/version` and includes it in startup logs.

```sh
make build VERSION=0.4.2
./servlab-containered -port 8080
```

The dashboard source is in `frontend/` (Vue 3, Vite, TypeScript, Tabler Icons, CSS). Node.js 20 or 22+ is required. For local UI development, start the Go API on port 8080, then run `cd frontend && npm ci && npm run dev`; Vite proxies `/api` to `http://127.0.0.1:8080` by default. Override the target with `SERVLAB_API_TARGET` if needed.

`make build` creates the Vue/Vite static site, copies it into `web/`, then embeds it in the Go binary. The Go SPA handler serves `index.html` as the fallback for client-side routes. The default Go build disables CGO and uses Podman's `containers_image_openpgp` build tag, so it does not require host GPG, btrfs, or device-mapper development packages. Node.js and npm are required for the frontend build step.

## API

Operational API endpoints require the bearer token, including health checks, command execution, file access, and network mutations. `GET /api/version`, `GET /api/setup-status`, and the one-time `POST /api/setup` are public. WebSocket log and terminal endpoints accept the token in the `access_token` query parameter because browser WebSocket clients cannot set an Authorization header; use TLS and avoid sharing/logging those URLs when exposing the panel beyond a trusted network. The console can execute arbitrary commands in any Podman container visible to the configured Podman socket. The file manager can read and modify the container filesystem, including mounted volumes and host bind mounts. Treat the API token like root-equivalent access to those containers and their mounted data.

- `GET /api/version` (public build version)
- `GET /api/health`
- `GET /api/containers` (all containers accessible to the Podman socket)
- `POST /api/containers`, JSON: `{"image":"docker.io/library/alpine:latest","name":"demo","ports":["8080:80/tcp"],"memoryBytes":268435456,"cpuQuota":50000}`
- `GET /api/containers/{id}` (inspect)
- `DELETE /api/containers/{id}` (removes the container; named volumes are preserved)
- `POST /api/containers/{id}/rename`, `/start`, `/stop`, `/restart`, `/pause`, `/unpause`
- `GET /api/containers/{id}/logs` (WebSocket, streams stdout/stderr)
- `GET /api/containers/{id}/terminal?shell=/bin/sh` (authenticated WebSocket interactive shell)
- `POST /api/containers/{id}/exec`, JSON: `{"command":["/bin/sh","-lc","id && pwd"]}` (30-second timeout, 1 MiB output limit per stream)
- `GET /api/containers/{id}/files?path=/` (direct child listing from container archive)
- `GET /api/containers/{id}/files/download?path=/path/to/file`
- `POST /api/containers/{id}/files/upload` (multipart `path` and `file`, 64 MiB maximum)
- `POST /api/containers/{id}/files/action`, JSON actions `mkdir`, `rename`, `delete`
- `GET /api/dockerhub/search?q=nginx&page=1&page_size=10` (Docker Hub public repository search; `q` is required, up to 100 characters; pages 1–25; page size 1–20)
- `GET /api/ghcr/packages?owner=cli&scope=org&page=1&per_page=20` (public GHCR packages for a GitHub user or organization; page size 1–30)
- `GET /api/ghcr/packages/{owner}/{name}/tags?scope=user&page=1&per_page=50` (public package versions and tags; page size 1–100). GHCR `scope` is `user` or `org`.
- `GET /api/images`, `POST /api/images/pull`, `DELETE /api/images/{id}`
- `GET /api/volumes`, `POST /api/volumes`, `DELETE /api/volumes/{name}`
- `GET /api/networks`, `POST /api/networks`, `GET /api/networks/{name}` (inspect), `DELETE /api/networks/{name}`. Network creation accepts `name`, optional `driver` (`bridge` by default), `subnet` (CIDR), `gateway` (must belong to the subnet), and the `internal`, `ipv6Enabled`, and `dnsEnabled` flags.
- `POST /api/networks/{name}/connect` and `/disconnect`, JSON: `{"containerId":"<container-id>"}`

The dashboard includes overview, containers, images, volumes, networks, and settings tabs. Container rows expose start/stop/restart/pause/unpause, logs, console, file manager, inspect, rename, and remove. Network details expose connected containers with connect/disconnect controls. Destructive actions require in-app confirmation; container removal preserves Podman volumes by default.

The Podman v5 Go bindings expose `NewConnection` as returning a `context.Context`, not a `*bindings.Connection`. This project wraps that context in its own `podman.Client` and links per-request cancellation to the binding context.

**Licensed under the Apache License, Version 2.0.**
