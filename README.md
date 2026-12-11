# ServLab Containered

A small self-hosted web panel skeleton for managing Podman containers. The HTTP server and frontend assets are shipped in one Go binary. The initial page is a placeholder; Nuxt static output can be copied into `web/` with `make embed`.

## Requirements

- Go 1.22 or newer
- Podman with its API socket enabled and accessible to the user running the app

## Run locally

```sh
export PODMAN_SOCKET="$XDG_RUNTIME_DIR/podman/podman.sock" # rootless example
# Or use /run/podman/podman.sock for a rootful Podman service.
make run # uses ./servlab.db while running via go run
```

The server binds to `127.0.0.1:8080` by default. On first start it creates `servlab.db` alongside the executable, stores a random API token there, and prints that token once in the structured log. On later starts it reuses the saved token. `SERVLAB_TOKEN` can be set to choose or rotate the token; the supplied value is saved to SQLite. The database file is owner-readable/writable only (`0600`). Provide the token as `Authorization: Bearer <token>` for API requests. Set `SERVLAB_ADDR=0.0.0.0` only when you intentionally want LAN access and have protected the host/network appropriately.

Configuration (flags override environment variables):

| Flag | Environment | Default |
| --- | --- | --- |
| `-addr` | `SERVLAB_ADDR` | `127.0.0.1` |
| `-port` | `SERVLAB_PORT` | `8080` |
| `-podman-socket` | `PODMAN_SOCKET` | `$XDG_RUNTIME_DIR/podman/podman.sock`, otherwise `/run/podman/podman.sock` |
| `-db` | `SERVLAB_DB_PATH` | `servlab.db` beside the executable |
| — | `SERVLAB_TOKEN` | Existing token is loaded from SQLite; if none exists, a random one is generated and saved |

## Build

```sh
make build
./servlab-containered -addr 127.0.0.1 -port 8080
```

The dashboard source is in `frontend/` (Nuxt 4.7.1, Vue, TypeScript, Tabler Icons, CSS). Node.js 22.22.3 or newer is required. For local UI development, start the Go API on port 8080, then run `cd frontend && npm ci && npm run dev`; the Nuxt dev server proxies `/api` to `http://127.0.0.1:8080` by default. Override the target with `SERVLAB_API_TARGET` if needed.

`make build` generates the Nuxt static site, copies it into `web/`, then embeds it in the Go binary. The Go SPA handler serves `index.html` as the fallback for client-side routes. The default Go build disables CGO and uses Podman's `containers_image_openpgp` build tag, so it does not require host GPG, btrfs, or device-mapper development packages. Node.js and npm are required for the frontend generation step.

## API

All `/api` endpoints require the bearer token, including health checks. The WebSocket log endpoint accepts the token in the `access_token` query parameter because browser WebSocket clients cannot set an Authorization header; use TLS and avoid sharing/logging those URLs when exposing the panel beyond localhost.

- `GET /api/health`
- `GET /api/containers` (only `io.servlab.managed=true`)
- `POST /api/containers`, JSON: `{"image":"docker.io/library/alpine:latest","name":"demo","ports":["8080:80/tcp"],"memoryBytes":268435456,"cpuQuota":50000}`
- `POST /api/containers/{id}/start`
- `POST /api/containers/{id}/stop`
- `POST /api/containers/{id}/restart`
- `GET /api/containers/{id}/logs` (WebSocket, streams stdout/stderr)
- `GET /api/images`, `POST /api/images/pull`, `DELETE /api/images/{id}`
- `GET /api/volumes`, `POST /api/volumes`, `DELETE /api/volumes/{name}`
- `GET /api/networks`, `POST /api/networks`, `DELETE /api/networks/{name}`

The dashboard includes overview, containers, images, volumes, networks, and settings tabs. Destructive image/volume/network actions ask for confirmation in the UI; Podman also refuses removal when a resource is in use.

The Podman v5 Go bindings expose `NewConnection` as returning a `context.Context`, not a `*bindings.Connection`. This project wraps that context in its own `podman.Client` and links per-request cancellation to the binding context.
