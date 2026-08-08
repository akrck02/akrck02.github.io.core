# Architecture & developer guide

Orientation for working in this codebase: how it's laid out, how a request and a
sync actually flow through the code, and how to extend it without breaking the
grain. For *running* things, see [RUNNING.md](RUNNING.md).

---

## Principles

1. **Read/write split.** `cmd/api` only reads; `cmd/cli` owns every mutation.
   The API surface has no write endpoints — if you're reaching for one, it
   belongs in the CLI.
2. **One SQLite file, WAL mode.** Both binaries open the same `DB_PATH`. The API
   reads while the CLI writes concurrently.
3. **cgo-free.** `modernc.org/sqlite` → single static binaries, trivial Docker.
4. **Curation is data, not code.** GitHub sync only touches volatile fields;
   curated decisions live in the DB (seeded rows + the overrides table), so a
   re-sync never clobbers them.
5. **Small, explicit packages, no cycles.** Shared types sit in `model` at the
   bottom; nothing imports "up".

---

## Package map

| Package | Responsibility | Key symbols |
| --- | --- | --- |
| `cmd/api` | Read-only server: wire config→db→router, serve, graceful shutdown | `main` |
| `cmd/cli` | Writer CLI: `migrate`/`seed`/`sync`/`daemon` dispatch, daemon loop | `main`, `runDaemon`, `withDB` |
| `config` | Env → `Config` with defaults | `Config`, `Load` |
| `model` | Shared serialized types (`projects.json` + photos shape) | `Project`, `ProjectsIndex`, `Override`, `Photo`, `Album`, `Exif`, `Kind` |
| `database` | SQLite connection + pragmas | `GetConnection`, `Connect`, `Close` |
| `database/dal` | Typed SQL against the store | `UpsertProject`, `UpdateLiveFields`, `ListProjects`, `UpsertPhoto`, `ListPhotos`, `GetExif`, `Execer`/`Querier` |
| `migrations` | Embedded `*.sql`, applied once, tracked | `Apply` |
| `service` | Business logic by domain | `Projects`, `ProjectsCache`, `GitHub`, `Photos`, `Pipeline`, `Health`, `SeedFromJSON`, curation |
| `httpx` | HTTP router, middleware, read handlers | `Router`, `projectsHandler`, `photosHandler`, `imageHandler`, `healthHandler` |
| `webhook` | GitHub webhook verify + handler (writer-side) | `Verify`, `Handler`, `IsPush` |
| `sdk/logger` | Minimal emoji logger | `Log/Success/Error/Warning` |

### Dependency direction

```
cmd/api ─┐                         cmd/cli ─┐
         ▼                                  ▼
       httpx ──► service ──► database/dal ──► database
         │          │            │
         └──────────┴────────────┴──► model   (leaf: imported by all, imports none)
config ──► sdk/logger        webhook ──► (stdlib only)
```

No package imports one "above" it. `model` is the leaf so `dal`, `service`, and
`httpx` can all speak the same types without a cycle. When you add a shared type,
it goes in `model`.

---

## Data flow: `GET /api/projects` (read path)

```
HTTP GET /api/projects
  └─ httpx.Router → middleware chain (recoverer → requestLogger → cors)
      └─ projectsHandler.ServeHTTP
          └─ service.ProjectsCache.Get()            ← stale-while-revalidate
              └─ (on miss/stale) renderer:
                  └─ service.Projects.Index()
                      ├─ dal.ListProjects(db)       ← all rows + kind
                      ├─ dal.ListOverrides(db)      ← curation patches
                      ├─ applyOverride(...) per row
                      └─ sortProjects(...)          ← featured-first, then stars
                  └─ json.Marshal + sha256 → (body, etag)
          └─ ETag / If-None-Match → 304, else 200 + body
```

**Where to make changes:**
- New field in the payload → `model.Project` (+ JSON tag), DB column
  (a migration), `dal` scan/upsert, done. `Index()` and the handler are generic.
- Different ordering/filtering → `service.sortProjects` / `Index`.
- Cache/HTTP semantics (TTL, headers) → `service/projects_cache.go`,
  `httpx/projects.go`.

The cache means the DB is read at most once per `CACHE_TTL`, not per request.

---

## Data flow: `cli sync` (write path)

```
cli sync
  └─ withDB(cfg, fn)                     ← open DB + apply migrations
      └─ service.GitHub.Sync(ctx)        ← blocks on syncMu (single-flight)
          └─ runSync:
              for each page of ListByUser(user):
                for each repo:
                  ├─ fork? excluded?  → skip           (service/curation.go)
                  ├─ dal.UpdateLiveFields(id, stars, archived, pushedAt)
                  │     └─ rows==1 → "updated" (curation preserved)
                  │     └─ rows==0 → new repo:
                  │           dal.UpsertProject(newSoftware(repo), software) → "added"
              └─ SyncResult{Updated, Added, Skipped}
          └─ classifyErr → ErrRateLimited on 403/limit
```

`UpdateLiveFields` deliberately updates **only** `stars`, `archived`,
`pushed_at`. Everything else (name, description, featured, docs, engine,
platforms, screenshots, kind) is curated and left alone — this is the mechanism
that lets sync run repeatedly without erasing hand-tuning.

**Curation lives in two places:**
- **Seeded rows** — `cli seed` imports a `projects.json` (games/featured/docs
  already decided) into the DB. Sync matches by `id` and only refreshes live
  fields.
- **Overrides table** (`project_overrides`) — patches applied at *read* time in
  `applyOverride`, so they win even over seeded values and survive any re-sync.
  Add a curated description/featured/docs here, not by editing synced rows.

---

## Data flow: images (`cli ingest` → `GET /img/...`)

**Write (CLI):**
```
cli ingest
  └─ service.Pipeline.IngestDir(db)          ← walk IMAGES_DIR (skips DERIVED_DIR)
      per new image (content hash unseen):
        ├─ imaging.Decode(AutoOrientation)   ← EXIF-correct orientation
        ├─ saveDerivative thumb (≤600, q72)  → DERIVED_DIR/thumb/<id>.jpg
        ├─ saveDerivative display (≤2000)    → DERIVED_DIR/display/<id>.jpg
        ├─ makeLQIP (≤24px → base64 data URI)
        ├─ extractExif (goexif)              → model.Exif
        └─ dal.UpsertPhoto + dal.UpsertExif
```
`id` = hash of the original's bytes, so ingest is idempotent (unchanged files
skip) and derivative URLs are immutable/cacheable.

**Read (API):**
```
GET /api/photos           → service.Photos.Index() → dal.ListPhotos → group by album
GET /api/photos/{id}/exif → service.Photos.Exif(id) → dal.GetExif (404 if none)
GET /img/{tier}/{name}    → imageHandler:
     thumb|display → DERIVED_DIR/<tier>/<name>  (immutable cache + ETag)
     original      → dal.OriginalPath(id) → stream the original from disk
```
Derivatives are JPEG only (cgo-free encode); WebP/AVIF would need a cgo encoder,
which we avoid to keep single static binaries.

## Data flow: `cli daemon`

```
runDaemon:
  trigger("startup")                     ← initial sync
  if GITHUB_WEBHOOK_SECRET:
     http server on WEBHOOK_ADDR:
       POST /webhooks/github → webhook.Handler(secret, onPush)
          onPush = go trigger("webhook")
  ticker every SYNC_INTERVAL → trigger("tick")
  <-ctx.Done() (SIGINT/SIGTERM) → shutdown webhook server, return

trigger(reason):
  GitHub.TrySync(ctx)                    ← syncMu.TryLock()
     ran=false  → "already running, skipped"   (single-flight)
     ErrRateLimited → warn, wait for next tick
     else → log updated/added/skipped
```

Ticker and webhook both call `TrySync`, which no-ops if a sync already holds the
lock — so overlapping triggers coalesce instead of stacking.

---

## Storage & schema

Migrations are embedded `*.sql` in `migrations/`, applied in filename order,
each recorded in `schema_migrations` (so re-runs are no-ops). See
`migrations/0001_init.sql`.

- `projects` — one row per project; `kind ∈ {software, game}`; array-ish fields
  (`stack`, `tags`, `platforms`) stored as JSON text; `screenshots` nullable.
- `project_overrides` — curation patches keyed by `id`; nullable columns mean
  "leave as-is".
- `photos` — one row per image (id = content hash), album, original path, full
  dimensions, LQIP, taken_at.
- `photo_exif` — per-photo camera metadata (FK → `photos`, cascade delete).
- `schema_migrations` — applied migration filenames.

`dal` owns all SQL. It exposes `Execer`/`Querier` so every function runs against
either a `*sql.DB` or a `*sql.Tx` (seeding batches in a transaction; sync writes
row-by-row).

---

## The SWR cache (`service/projects_cache.go`)

`ProjectsCache` wraps `Projects` with a TTL:

- **Cold** (`body == nil`) → render synchronously, store, return.
- **Fresh** (`age ≤ ttl`) → return the cached copy, no DB read.
- **Stale** (`age > ttl`) → return the cached copy *immediately*, and if no
  refresh is running, launch one in the background (single-flight via the
  `refreshing` flag). A failed refresh keeps the last-good copy.

The constructor is split so tests can inject a fake clock and a counting render
function:

```go
NewProjectsCache(p *Projects, ttl)                  // production
newProjectsCache(render, ttl, now func() time.Time) // tests
```

---

## How to… (extending the code)

### Add an API endpoint (read-only)
1. Add a handler in `httpx/` (struct + `ServeHTTP`), backed by a `service` type.
2. Register it in `httpx/Router`: `mux.Handle("GET /api/whatever", ...)`.
   Method+path patterns are Go 1.22 `ServeMux` — wrong method → 405 for free.
3. Keep it GET-only; writes belong in the CLI.

### Add a schema change
1. New file `migrations/000N_description.sql` (filename order = apply order).
2. Update `dal` scans/inserts and `model` if the shape changes.
   Never edit an already-applied migration — add a new one.

### Add a CLI command
1. New `case "name":` in `cmd/cli/main.go`'s switch; do work inside
   `withDB(cfg, func(db){...})` so migrations + open/close are handled.
2. Add a line to `usage()`.

### Add a field that GitHub should keep live
1. Column via migration + `model.Project` field + `dal` scan/upsert.
2. Add it to `dal.UpdateLiveFields` **only if** it should be overwritten on every
   sync. If it's curated, leave it out (that's the default and the safe choice).

### Add a curation override
Insert into `project_overrides` (via a future `cli override` command or SQL). It
applies at read time in `service.applyOverride` — no re-sync needed.

---

## Conventions

- **Logging** via `sdk/logger` (`Success`/`Warning`/`Error`), not `fmt`/`log`
  directly.
- **Errors** bubble up; the top-level (`main`/handler) decides exit code or HTTP
  status. Sentinel errors (`service.ErrRateLimited`) for cases callers branch on;
  wrap with `%w`.
- **Config** only in `config`; read env once at startup into `Config` and pass it
  down. No `os.Getenv` scattered in packages.
- **Time/IO in handlers**: keep handlers thin; real work lives in `service`.

---

## Testing

`make test` → `go test -race ./...`. Patterns used:

- **DB tests** open a temp-dir SQLite via a local `openDB(t)` helper (see
  `database/dal/projects_test.go`, `service/projects_test.go`) — real SQLite, no
  mocks, `t.TempDir()` for isolation.
- **HTTP tests** drive `httpx.Router` with `httptest` (`httpx/httpx_test.go`) —
  status codes, ETag/304, CORS, method routing.
- **Cache tests** use the injectable `newProjectsCache` with a fake clock and a
  counting render fn to assert SWR, single-flight, and keep-last-good behavior
  deterministically (no `time.Sleep` races on the logic itself).
- **Webhook tests** cover `Verify` (valid/tampered/wrong-secret) and the handler
  status matrix.
- **Unexported** helpers are tested from an internal `package X` test file
  (e.g. `service/curation_test.go`); everything else uses `package X_test`.

The GitHub sync's network path isn't unit-tested (it hits the live API); it's
exercised via `cli sync` / `cli daemon` in manual/integration runs.

---

## Where things are (quick index)

- Payload shapes → `model/project.go`, `model/photo.go`
- SQL → `database/dal/projects.go`, `database/dal/photos.go`; schema → `migrations/*.sql`
- Projects read + sort + overrides → `service/projects.go`; cache → `service/projects_cache.go`
- GitHub sync + curation → `service/github.go`, `service/curation.go`; seeding → `service/seed.go`
- Image pipeline + EXIF → `service/images.go`; photos read → `service/photos.go`
- HTTP → `httpx/router.go`, `httpx/*.go` (projects, photos, images, health)
- Webhook → `webhook/webhook.go`
- Wiring → `cmd/api/main.go`, `cmd/cli/main.go`
