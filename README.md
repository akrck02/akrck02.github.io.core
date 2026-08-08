# akrck02.github.io.core

Backend service for **akrck02.org** — syncs project/photo data from GitHub, runs
the image pipeline, and serves a JSON + image API to the static frontend.

Organized into small, explicit packages (`service/`, `database/` + `dal/`,
`httpx/`, `sdk/logger`, `migrations/`). See the `BACKEND-PLAN` in the akrck02
vault for the full roadmap.

## Architecture

Two binaries over one SQLite file:

- **`cmd/api`** — the **read-only** public HTTP API the web frontend consumes.
  It only serves data (GET) and never mutates it. Applies schema migrations on
  boot so it self-inits.
- **`cmd/cli`** — the **writer/admin** tool. Owns every mutation: migrations,
  seeding, GitHub sync (and future curation overrides). Run from a trusted
  machine; none of this is exposed over HTTP.

```
web ──GET──▶ cmd/api ──read──▶ core.db ◀──write── cmd/cli ──▶ GitHub
```

## Status

- **Phase 0** — scaffold (config → db → migrations → serve, `/healthz`). ✅
- **Phase 1** — `GET /api/projects` (byte-compatible with projects.json, ETag),
  seed + GitHub sync moved into the CLI. ✅
- **Phase 2** — `cli daemon`: periodic single-flight sync + HMAC-verified GitHub
  webhook listener; rate-limit-aware sync; API stale-while-revalidate cache. ✅
- **Phase 3** — image pipeline (`cli ingest`: thumb/display/LQIP + EXIF,
  content-addressed, cgo-free) and read APIs `GET /api/photos`,
  `GET /api/photos/{id}/exif`, `GET /img/{tier}/{name}`. ✅
- **Phase 5** — containerized: one static image ships both binaries;
  `docker compose` runs api + sync daemon over a shared volume. ✅

## Layout

```
cmd/api/           read-only HTTP server (wire + graceful shutdown)
cmd/cli/           writer CLI: migrate / seed / sync
config/            env parsing (defaults for zero-config boot)
httpx/             router, middleware (log/CORS/recover), read handlers
service/           business logic by domain (health, projects, seed, github)
database/          SQLite connection (modernc, WAL) + dal/ query layer
migrations/        embedded .sql, applied on boot, tracked in schema_migrations
model/             shared serialized types (projects.json shape)
sdk/logger/        minimal logger
```

## Quick start

```sh
make build                                    # → bin/api, bin/cli

# populate + refresh the store (writer)
DB_PATH=core.db PROJECTS_SEED=../akrck02.github.io/resources/data/projects.json \
  ./bin/cli seed
DB_PATH=core.db ./bin/cli sync

# serve it (read-only)
DB_PATH=core.db ./bin/api
curl -s localhost:8080/api/projects           # { "software": [...], "games": [...] }
```

Or with Docker — one image, both binaries:

```sh
docker compose up -d --build                  # api on :8080 + sync daemon
```

## Docs

- **[docs/RUNNING.md](docs/RUNNING.md)** — build and run each component (API, CLI
  subcommands, daemon), env reference, deployment (Docker/compose, systemd/cron),
  troubleshooting.
- **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)** — developer guide: package
  layout, how a request and a sync flow through the code, the data model, and how
  to extend it (new endpoint / migration / CLI command / synced field).

## Notes

- **SQLite driver**: cgo-free `modernc.org/sqlite`, so each binary is a single
  static file.
- **Tests**: `make test` (`go test -race ./...`).
