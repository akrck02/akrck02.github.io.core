# Running the backend

This service is **two binaries over one SQLite file**:

| Binary | Role | Writes data? |
| --- | --- | --- |
| `bin/api` | Read-only public HTTP API the web frontend consumes | No |
| `bin/cli` | Writer/admin: migrations, seed, GitHub sync, daemon | Yes |

```
web ──GET──▶ bin/api ──read──▶ core.db ◀──write── bin/cli ──▶ GitHub
```

Both share the same `DB_PATH`. The API only reads; every mutation goes through
the CLI. SQLite runs in WAL mode, so the API can serve while the CLI writes.

---

## Prerequisites

- **Go 1.25+** (`go version`)
- **make** (optional, for the shortcuts below)
- No cgo / C toolchain needed — SQLite is the cgo-free `modernc.org/sqlite`, so
  builds are single static binaries.

---

## Build

```sh
make build          # → bin/api and bin/cli
# or directly:
go build -o bin/api ./cmd/api
go build -o bin/cli ./cmd/cli
```

Other make targets: `make api`, `make cli`, `make run-api`, `make test`,
`make vet`, `make fmt`, `make clean`.

---

## Quick start (local)

```sh
# 1. build
make build

# 2. populate the store from the frontend's projects.json (writer)
DB_PATH=core.db \
PROJECTS_SEED=../akrck02.github.io/resources/data/projects.json \
  ./bin/cli seed

# 3. refresh live stars / pushed_at from GitHub (writer)
DB_PATH=core.db ./bin/cli sync

# 4. serve it (read-only)
DB_PATH=core.db ./bin/api
```

Then:

```sh
curl -s localhost:8080/healthz            # {"status":"ok"}
curl -s localhost:8080/api/projects       # { "software": [...], "games": [...] }
```

---

## The API — `bin/api`

Read-only HTTP server. Applies schema migrations on boot (so it can start
against a fresh DB) but never writes data.

```sh
DB_PATH=core.db ADDR=":8080" ./bin/api
```

Relevant env: `ADDR`, `DB_PATH`, `CACHE_TTL`, `CORS_ORIGINS`
(see [Configuration](#configuration)).

### Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness + DB ping → `{"status":"ok"}` |
| `GET` | `/api/projects` | `{ software, games }` — same shape as `projects.json` |
| `GET` | `/api/photos` | `{ albums: [...] }` — photos grouped by album |
| `GET` | `/api/photos/{id}/exif` | EXIF for a photo (404 if unknown) |
| `GET` | `/img/{tier}/{name}` | Image bytes; `tier ∈ thumb\|display\|original` |

Image responses are content-addressed and immutable
(`Cache-Control: public, max-age=31536000, immutable`), with `ETag`/`If-None-Match`
and range support.

`/api/projects` sends a strong `ETag` and honours `If-None-Match` (→ `304`):

```sh
etag=$(curl -sI localhost:8080/api/projects | awk -F': ' '/[Ee]tag/{print $2}' | tr -d '\r')
curl -s -o /dev/null -w '%{http_code}\n' -H "If-None-Match: $etag" localhost:8080/api/projects  # 304
```

The response is served from an in-memory **stale-while-revalidate** cache
(`CACHE_TTL`, default 60s): the API returns instantly and refreshes in the
background, so it picks up CLI writes within one TTL without a per-request DB read.

Writes are rejected — it is read-only (`POST /api/projects` → `405`).

---

## The CLI — `bin/cli`

All data mutations. Run from a trusted machine; none of this is exposed over HTTP
(except the daemon's private webhook listener).

```
cli migrate          apply schema migrations
cli seed [path]      seed projects from a projects.json (arg or PROJECTS_SEED)
cli sync             sync live repo data from GitHub (once)
cli ingest           process images from IMAGES_DIR into derivatives + EXIF
cli daemon           run periodic sync + webhook listener until stopped
cli help             show usage
```

Every command opens `DB_PATH` and applies migrations first, so each is
self-sufficient.

### `migrate`

Apply schema migrations and exit. Useful to pre-create the DB.

```sh
DB_PATH=core.db ./bin/cli migrate
```

### `seed [path]`

Bootstrap the `projects` table from a `projects.json`. Only runs when the table
is **empty** (re-seeding a populated DB is a no-op, so it never clobbers live
data). Path comes from the argument or `PROJECTS_SEED`.

```sh
DB_PATH=core.db ./bin/cli seed ../akrck02.github.io/resources/data/projects.json
# or
DB_PATH=core.db PROJECTS_SEED=../akrck02.github.io/resources/data/projects.json ./bin/cli seed
```

### `sync`

One-shot GitHub sync. Refreshes the volatile fields (**stars, pushed_at,
archived**) on known repos and adds genuinely-new, non-excluded repos as
software. Curated fields (name, description, featured, docs, engine, platforms,
screenshots, games classification) are preserved.

```sh
DB_PATH=core.db GITHUB_TOKEN=ghp_xxx ./bin/cli sync
# → updated=48 added=7 skipped=11
```

`GITHUB_TOKEN` is optional but recommended — it raises the rate limit and allows
private repos. `GITHUB_USER` selects the account (default `akrck02`).

### `ingest`

Process images. Walks `IMAGES_DIR`, and for each new original generates
`thumb` (≤600px) + `display` (≤2000px) JPEG derivatives under `DERIVED_DIR`,
plus a tiny blurred **LQIP** data-URI and extracted **EXIF**, recording it all in
the DB. Photos are **content-addressed** (hash of the original), so re-runs skip
unchanged files. Album = the first subdirectory under `IMAGES_DIR` (files at the
root → `default`). Auto-orients via EXIF.

```sh
IMAGES_DIR=./images DERIVED_DIR=./derived DB_PATH=core.db ./bin/cli ingest
# → added=12 skipped=0 failed=0
```

`DERIVED_DIR` must be the same for `cli ingest` (writes) and `bin/api` (serves).
Derivatives are JPEG (cgo-free encode); WebP/AVIF would require a cgo encoder.

### `daemon`

Long-running writer: an initial sync, then a sync every `SYNC_INTERVAL`. When
`GITHUB_WEBHOOK_SECRET` is set it also serves an HMAC-verified
`POST /webhooks/github` on `WEBHOOK_ADDR` that triggers a sync on push. Syncs are
single-flight, so overlapping triggers (tick + webhook) never pile up. Rate-limit
errors are logged and retried on the next tick. Stops cleanly on SIGINT/SIGTERM.

```sh
DB_PATH=core.db \
GITHUB_TOKEN=ghp_xxx \
SYNC_INTERVAL=30m \
GITHUB_WEBHOOK_SECRET=$(openssl rand -hex 20) \
WEBHOOK_ADDR=":8081" \
  ./bin/cli daemon
```

The webhook listener also exposes `GET /healthz`. Point a GitHub repo/org webhook
at `https://<private-host>:8081/webhooks/github` with content-type
`application/json` and the same secret.

> Prefer no long-running process? Skip the daemon and run `cli sync` from cron or
> a systemd timer instead (see below).

---

## Configuration

All config is environment variables (defaults shown).

| Var | Default | Used by | Purpose |
| --- | --- | --- | --- |
| `ADDR` | `:8080` | api | HTTP bind address |
| `DB_PATH` | `core.db` | api, cli | SQLite file (shared) |
| `CACHE_TTL` | `60s` | api | Stale-while-revalidate window |
| `CORS_ORIGINS` | `https://akrck02.org` | api | Comma-separated allow-list |
| `GITHUB_TOKEN` | – | cli | PAT to raise the sync rate limit |
| `GITHUB_USER` | `akrck02` | cli | Account to sync |
| `PROJECTS_SEED` | – | cli | Default `projects.json` for `seed` |
| `SYNC_INTERVAL` | `30m` | cli daemon | Periodic sync cadence |
| `GITHUB_WEBHOOK_SECRET` | – | cli daemon | Enables the webhook listener |
| `WEBHOOK_ADDR` | `:8081` | cli daemon | Webhook bind address (keep private) |
| `IMAGES_DIR` | `images` | cli ingest | Originals to ingest |
| `DERIVED_DIR` | `derived` | cli ingest, api | Generated derivatives (written + served) |

Durations use Go syntax: `30m`, `90s`, `1h30m`.

---

## Deployment (homelab)

Two long-lived processes — the read-only **api** and the writer **sync** daemon —
behind a reverse proxy, sharing one data dir. Run them with Docker Compose
(below) or as systemd units.

### Docker / Compose (recommended)

One image ships **both** binaries (`/app/api`, `/app/cli`); compose runs `api`
for one service and `cli daemon` for the other, over a shared `core-data` volume.
The image is a fully static, cgo-free binary on `distroless/static` (CA certs
included for GitHub HTTPS).

```sh
# secrets (optional): create a .env next to docker-compose.yml
printf 'GITHUB_TOKEN=ghp_xxx\nGITHUB_WEBHOOK_SECRET=%s\n' "$(openssl rand -hex 20)" > .env

docker compose up -d --build      # or: make docker-up
```

- **api** → published on `:8080` (put Caddy/Traefik in front for TLS).
- **sync** → runs the daemon (periodic sync; webhook on `:8081`, kept internal —
  uncomment its `ports` only if you point a GitHub webhook at the host).

One-off commands run against the same volume:

```sh
# seed: mount a projects.json in and point PROJECTS_SEED at it
docker compose run --rm -v "$PWD/projects.json:/seed.json" \
  -e PROJECTS_SEED=/seed.json sync /app/cli seed

# ingest images (drop originals into the volume's /data/images first)
docker compose run --rm sync /app/cli ingest

docker compose logs -f sync        # watch syncs
docker compose down                # stop
```

Build just the image: `make docker` (`docker build -t akrck-core .`).

### systemd — API (public, read-only)

`/etc/systemd/system/akrck-api.service`:

```ini
[Unit]
Description=akrck02 core API (read-only)
After=network.target

[Service]
ExecStart=/opt/akrck/bin/api
Environment=DB_PATH=/var/lib/akrck/core.db
Environment=ADDR=127.0.0.1:8080
Environment=DERIVED_DIR=/var/lib/akrck/derived
Environment=CORS_ORIGINS=https://akrck02.org
Restart=on-failure
DynamicUser=yes
StateDirectory=akrck

[Install]
WantedBy=multi-user.target
```

### systemd — daemon (writer)

`/etc/systemd/system/akrck-sync.service`:

```ini
[Unit]
Description=akrck02 core sync daemon (writer)
After=network.target

[Service]
ExecStart=/opt/akrck/bin/cli daemon
Environment=DB_PATH=/var/lib/akrck/core.db
Environment=GITHUB_TOKEN=ghp_xxx
Environment=SYNC_INTERVAL=30m
Environment=GITHUB_WEBHOOK_SECRET=change-me
Environment=WEBHOOK_ADDR=127.0.0.1:8081
Restart=on-failure
DynamicUser=yes
StateDirectory=akrck

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl enable --now akrck-api akrck-sync
```

Point Caddy/Traefik at `127.0.0.1:8080` for `akrck02.org/api` (TLS auto), and
expose `/webhooks/github` only if you use GitHub webhooks.

### Alternative — no daemon, use a timer

`akrck-sync.service` (oneshot) + `akrck-sync.timer`:

```ini
# akrck-sync.service
[Service]
Type=oneshot
ExecStart=/opt/akrck/bin/cli sync
Environment=DB_PATH=/var/lib/akrck/core.db
Environment=GITHUB_TOKEN=ghp_xxx
DynamicUser=yes
StateDirectory=akrck
```

```ini
# akrck-sync.timer
[Timer]
OnCalendar=*:0/30      # every 30 minutes
Persistent=true
[Install]
WantedBy=timers.target
```

Or plain cron: `*/30 * * * * DB_PATH=/var/lib/akrck/core.db /opt/akrck/bin/cli sync`.

### Frontend

Point the site's data fetch at `https://akrck02.org/api/projects` (keep the
committed `projects.json` as an offline fallback). See the frontend migration
note in the `BACKEND-PLAN` in the akrck02 vault.

---

## Troubleshooting

- **`bind: address already in use`** — another instance holds the port. Find it:
  `lsof -ti tcp:8080 | xargs kill`.
- **`sync … rate limited`** — GitHub's unauthenticated limit is 60/hr per IP. Set
  `GITHUB_TOKEN`. The daemon logs it and retries next tick; a one-shot `sync`
  exits non-zero.
- **API shows stale data** — it caches for `CACHE_TTL` (default 60s). Lower it,
  or wait one window after a CLI write.
- **Webhook returns 401** — signature mismatch: the sender's secret must equal
  `GITHUB_WEBHOOK_SECRET`, content-type `application/json`, and the body must be
  unmodified by any proxy.

---

## Tests

```sh
make test        # go test -race ./...
```
