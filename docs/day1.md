# Day 1: Skeleton, gin, middleware, Compose, migrations

Goal: both binaries start on gin, log one line per request, turn errors and panics into the JSON envelope, and shut down gracefully. Postgres runs in Compose and the store migrates the full schema at startup.

Every step lists **what we need**, **where it is**, **what to read**, and **how to check it**.

---

## Step 0: Project setup

**What we need**
- Dependencies: gin (HTTP), pgx v5 (Postgres driver and pool), goose v3 (migrations).
- Make targets for running both binaries, checks, and the database (`db-up`, `db-down`, `db-reset`, `db-psql`, `migrate-create`). There's no `migrate` target, because the store migrates when it starts.
- A `STORE_ADDR` and an `ADMIN_ADDR` variable. Both binaries load the same `.env`, so one shared address variable would make them collide.
- The layer-rules table in the README. It's the checklist for every later change.

**Where:** [go.mod](../go.mod), [Makefile](../Makefile), [.env.example](../.env.example), [README.md](../README.md)

**Read**
- `go help modules`, `go mod tidy`
- GNU Make: phony targets, `$(VAR)`, `@` to hide a command

**Check:** `go mod tidy` runs clean.

---

## Step 1: Config

**What we need**
- `config.Load(getenv)`, which turns environment variables into a `*Config`. `getenv` is passed in: `os.Getenv` in main and a map in tests, so tests never touch the real environment.
- Defaults: `APP_ENV=Production`, `LOG_FORMAT=text`, `LOG_LEVEL=info`, `STORE_ADDR=:5200`, `ADMIN_ADDR=:5194`. Only `DATABASE_URL` is required.
- Validation that collects **every** problem and returns them with `errors.Join`.
- Enum values (`APP_ENV`, `LOG_FORMAT`, `LOG_LEVEL`) are case-insensitive. `DATABASE_URL` is used exactly as given.

**Fixed from your version**
- `DATABASE_URL` was lowercased, which breaks any URL with a mixed-case password, user or database name.
- `STORE_ADDR` and `ADMIN_ADDR` were required. They're now optional with defaults.
- `DatabaseUrl` is now `DatabaseURL` (Go keeps acronyms in one case).
- Error messages start lowercase and name the variable (Go convention for error strings).

**Where:** [internal/config/config.go](../internal/config/config.go), [internal/config/config_test.go](../internal/config/config_test.go)

**Read**
- `errors.Join`
- `slog.Level.UnmarshalText`
- Go Wiki "CodeReviewComments": the sections on Initialisms and Error Strings
- Table-driven tests and `t.Run` / `t.Parallel` (the `testing` package docs)

**Check:** `go test -race ./internal/config`

---

## Step 2: Logger, `main`/`run`, the shared server

**What we need**
- `platform.NewLogger(w, level, format)`, which returns a text or JSON slog logger.
- `platform.Serve(ctx, logger, addr, handler)`, used by both binaries. It:
  - listens first, so "address already in use" is returned before anything logs "listening"
  - sets server timeouts (`ReadHeaderTimeout` guards against slowloris)
  - sends net/http's own error log through slog
  - on Ctrl-C / SIGTERM, calls `Shutdown` with a 10 s limit so in-flight requests finish
  - does **not** set `BaseContext` from the signal context. That would cancel every in-flight request the moment the signal arrives.
- A small `main` that sets up the signal context, calls `run`, then `stop()` **before** `os.Exit(1)` (`os.Exit` skips defers).
- A `run(ctx, getenv, stdout) error` that does the wiring: config → logger → gin mode → DB pool (→ migrate, store only) → router → `Serve`.
- `gin.SetMode(gin.ReleaseMode)` outside Development, so gin doesn't print debug output.
- The gin engine is only an `http.Handler` handed to our server. `engine.Run()` is never used: it has no timeouts and no graceful shutdown.

**Fixed from your version:** `cmd/store/main.go` didn't compile, and `cmd/admin/main.go` was missing its `adminapi` import and `os.Exit(1)`.

**Where:** [internal/platform/logger.go](../internal/platform/logger.go), [internal/platform/server.go](../internal/platform/server.go), [cmd/store/main.go](../cmd/store/main.go), [cmd/admin/main.go](../cmd/admin/main.go)

**Read**
- `net/http`: `Server` (every timeout field), `Server.Shutdown`, `ErrServerClosed`, `Server.BaseContext`
- `os/signal.NotifyContext`
- `log/slog`: `NewTextHandler`, `NewJSONHandler`, `NewLogLogger`
- gin: `SetMode`, and why `Engine` implements `http.Handler`
- Mat Ryer, "How I write HTTP services in Go after 13 years" (the `run` function pattern)

**Check:** start the store twice; the second fails with `listen :5200: ... address already in use`. Ctrl-C prints `shutting down` → `stopped`.

---

## Step 3: Router skeleton and embedded frontend

**What we need**
- `gin.New()`, not `gin.Default()`, because our own middleware replaces gin's Logger and Recovery.
- `HandleMethodNotAllowed = true`, so a wrong method on a known path is a 405, not a 404.
- `ContextWithFallback = true`, so `c.Value(...)` falls back to the request context.
- `SetTrustedProxies(nil)`. `ClientIP()` is then the real remote address; `X-Forwarded-For` isn't trusted.
- `NoMethod` → JSON 405. `NoRoute` → JSON 404 for `/api/*` or any non-GET/HEAD request; everything else goes to the embedded frontend files.
- `/alive` only in Development.
- An `/api/v1` group with `MaxBody(1 MB)`. Routes are added from Day 2.
- `mapError` per API package. Domain errors are mapped in `storeapi`/`adminapi`, so `httpx` never imports domain packages.
- `web/embed.go` with `//go:embed`, plus a placeholder `index.html` in each folder (`go:embed` fails on an empty directory).

**Fixed from your version**
- `noRoute` used `http.ErrNotFound` (a net/http error) instead of `httpx.ErrNotFound`, so it produced a 500 instead of a JSON 404.
- `web.Admin()` returned the `store` folder.
- The `web/store` and `web/admin` folders didn't exist.

**Where:** [internal/storeapi/router.go](../internal/storeapi/router.go), [internal/adminapi/router.go](../internal/adminapi/router.go), [web/embed.go](../web/embed.go), [web/store/index.html](../web/store/index.html), [web/admin/index.html](../web/admin/index.html)

**Read**
- gin docs: "Using middleware", "Grouping routes", `NoRoute`, `NoMethod`, `HandleMethodNotAllowed`, `SetTrustedProxies`
- gin's README section on its radix-tree router: why `/*filepath` next to `/api/v1/...` conflicts
- `embed` package docs (the `all:` prefix and the empty-directory rule), `io/fs.Sub`, `http.FileServerFS`

**Check:** [internal/storeapi/router_test.go](../internal/storeapi/router_test.go) covers `/alive` in dev and prod, the 405, the API 404, the non-GET 404, and `/` serving HTML.

---

## Step 4: The error envelope

**What we need**
- `APIError{Status, Code, Message, Fields}`. It's an `error`, so handlers return it like any other error.
- One JSON shape for every error: `{"error":{"code","message","fields"}}`.
- `Abort(c, err)`: handlers only **report** an error.
- `ErrorHandler`: **one** place that **decides** what to do with it. It runs after `c.Next()` and takes `c.Errors.Last()`.
  - An `*APIError` (also when wrapped) is used as is.
  - Otherwise, `mapErr` is tried (domain sentinels, from Day 2 on).
  - Otherwise, the error becomes a 500 `internal`. The real error goes to the log, **never** to the client.
  - Only 5xx are logged as errors. 4xx are visible in the access line.
  - If the handler already wrote a response, it's too late to change it. The error is logged and the body is left alone.

**Fixed from your version:** the typo "occured" in the 500 message.

**Where:** [internal/httpx/errors.go](../internal/httpx/errors.go), [internal/httpx/errors_test.go](../internal/httpx/errors_test.go)

**Read**
- gin: `Context.Error`, `Context.Errors`, `Abort`, `AbortWithStatusJSON`, `Writer.Written()`
- `errors.Is`, `errors.As`, `errors.AsType` (Go 1.26+), and `%w` wrapping
- Go blog: "Working with Errors in Go 1.13"

**Check:** `go test -race -run ErrorHandler -v ./internal/httpx`

---

## Step 5: Middleware

The order in both routers is `RequestID → AccessLog → Recovery → ErrorHandler → handler`.
- RequestID is outermost, so every log line, the access line included, has the ID.
- AccessLog is outside Recovery, so it sees the 500 that Recovery writes.
- ErrorHandler is inside Recovery, so a panic in the mapping code is still caught.

### 5a. RequestID
**What we need**
- Reuse an incoming `X-Request-ID` only if it's 1–64 characters of `[A-Za-z0-9._-]`. Otherwise generate one with `crypto/rand.Text()`.
- Store the ID in `c.Request.Context()` (services only receive a `context.Context`), under an unexported key type.
- Echo the ID in the response header, then call `c.Next()`.

**Fixed from your version**
- `c.Header(...)` and `c.Next()` were missing.
- `validRequestID` used `||`, so any ID of 64 characters or fewer passed. Its regex wasn't anchored (`[A-Za-z0-9._-]` matched one good character anywhere in the string), and it was recompiled on every request. It's now a plain loop over the bytes.

### 5b. AccessLog
**What we need**
- One `request` line per request with method, path, route, status, bytes, duration, request_id and completed.
- The line is written in a `defer`, so it's still written when a panic unwinds through.
- `completed` is false when a panic escaped (an aborted connection). The level is Warn for that and for 5xx, Info otherwise.
- `c.Writer.Size()` is -1 when nothing was written, hence `max(size, 0)`.

### 5c. Recovery
**What we need**
- `recover()` in a defer.
- `http.ErrAbortHandler` is re-panicked unchanged. It's net/http's deliberate "close this connection" signal, not a bug.
- Any other panic is logged at Error with its value, the request_id and the stack.
- If the response has already started, `panic(http.ErrAbortHandler)` so the client sees a broken connection instead of a body that looks complete. Otherwise, write the 500 envelope.

### 5d. MaxBody
**What we need:** wrap the body in `http.MaxBytesReader`. Reading past the limit returns `*http.MaxBytesError` (turned into a 413 on Day 2).

**Where:** [internal/httpx/middleware.go](../internal/httpx/middleware.go)

**Read**
- gin: "Custom middleware", `c.Next()`, `c.Abort()`, `FullPath()`, `Writer.Status()` / `Size()`
- `context.WithValue`, especially the advice on unexported key types
- `crypto/rand.Text` (Go 1.24)
- `net/http.ErrAbortHandler`, `http.MaxBytesReader`
- `runtime/debug.Stack`
- Go blog: "Defer, Panic, and Recover"
- `slog.Logger.LogAttrs`

---

## Step 6: Middleware tests

**What we need**
- `TestMain` sets `gin.SetMode(gin.TestMode)`.
- `newTestEngine` builds the real stack around small test routes (ok, panic, panic after write, not found, internal error, error after write, a body-limited POST), with logs written as JSON to a buffer.
- Helpers decode the log lines, so tests check fields (`line["status"] == float64(500)`) instead of matching text. JSON numbers decode as `float64`.
- `t.Parallel()` everywhere, run with `-race`.

**What's covered**

| Test | Proves |
|---|---|
| `TestRecovery_PanicBecomes500JSON` | 500 `internal` envelope, the panic value isn't in the body, one panic line with a stack, and an access line with status 500 |
| `TestRecovery_KeepsServing` | panic → ok → panic on the same engine: one panic doesn't break later requests |
| `TestRecovery_PanicAfterWriteAborts` | `ServeHTTP` re-panics with `http.ErrAbortHandler`, and the access line has `completed=false` at WARN |
| `TestRequestID` | valid IDs echoed; missing, invalid and 65-char IDs replaced; the logged ID matches the header |
| `TestAccessLog` | exactly one line with the right method, path, route, status and bytes for 200 / 404 / no route / 405 / 500 |
| `TestMaxBody` | 10 bytes pass, 20 bytes give `*http.MaxBytesError` |
| `TestValidRequestID` | the character set and the 64-character limit |
| `TestErrorHandler*` | pass-through, wrapped errors, 500 mapping; "hunter2" is in the log and not in the body; only 5xx log "request failed"; an error after a write leaves the body alone |

**Where:** [internal/httpx/helpers_test.go](../internal/httpx/helpers_test.go), [internal/httpx/middleware_test.go](../internal/httpx/middleware_test.go), [internal/httpx/errors_test.go](../internal/httpx/errors_test.go)

**Read**
- `net/http/httptest`: `NewRecorder`, `NewRequest`
- `testing`: `TestMain`, `t.Helper`, `t.Parallel`
- Go blog: "Introducing the Go Race Detector"
- gin docs: "Testing"

**Check:** `go test -race -count=3 ./internal/...`

---

## Step 7: Compose, migrations, the pool

**What we need**
- [compose.yaml](../compose.yaml): postgres:17 with a healthcheck and pgweb on :8081 (same as v0).
- Two goose migrations:
  - `init`: `users`, `categories`, `products`, `orders`, `order_items`, created in FK order, with named constraints, the CASCADE FKs, `numeric(18,2)` and the 5 indexes. `orders.user_id` has **no FK**. The 5 unused Identity tables (v0 created them) are left out.
  - `passkeys`: `user_passkeys` + its index.
  - Each has a `-- +goose Down` that drops the tables in reverse FK order.
- `db.Open`: `ParseConfig` → `NewWithConfig` → `Ping` with a 5 s timeout. It closes the pool if the ping fails.
- `db.Migrate`: embed the SQL files, wrap the pool with `stdlib.OpenDBFromPool` (goose needs `database/sql`; closing that wrapper doesn't close the pool), and use the goose **Provider** API (no package globals). It logs one line per applied migration, or `schema up to date`.
- Only `cmd/store` migrates. `cmd/admin` opens and pings the pool but never migrates.

**Where:** [compose.yaml](../compose.yaml), [internal/db/migrations/](../internal/db/migrations/), [internal/db/pool.go](../internal/db/pool.go), [internal/db/migrate.go](../internal/db/migrate.go)

**Read**
- goose: "Provider" docs (`NewProvider`, `Up`, `MigrationResult`) and the SQL annotations (`-- +goose Up/Down`)
- pgx v5: `pgxpool.ParseConfig`, `NewWithConfig`, `Pool.Ping`, `stdlib.OpenDBFromPool`
- PostgreSQL: `GENERATED BY DEFAULT AS IDENTITY`, `ON DELETE CASCADE`, `numeric`
- Docker Compose: `healthcheck`, `depends_on: condition: service_healthy`, `up --wait`

**Check:** `make db-reset && make run-store` logs two `migration applied` lines. A second run logs `schema up to date`.

---

## Step 8: Verification (run on 2026-12-08)

| # | Check | Result |
|---|---|---|
| 1 | `make db-reset && make run-store` | ✅ two migrations applied, then `listening addr=[::]:5200` |
| 2 | restart | ✅ `schema up to date` |
| 3 | `curl -i :5200/alive` | ✅ 200 `Healthy`, `X-Request-Id`, one access line |
| 4 | `curl -i -X POST :5200/alive` | ✅ 405 envelope with `Allow: GET` |
| 5 | `curl -i :5200/api/v1/nope` | ✅ 404 envelope, `application/json; charset=utf-8` |
| 6 | `curl -i :5200/` | ✅ 200, placeholder HTML |
| 7 | `curl -i -X DELETE :5200/whatever` | ✅ 404 envelope |
| 8 | `curl -H 'X-Request-ID: trace-1' :5200/alive` | ✅ echoed, and `request_id=trace-1` in the log |
| 9 | `APP_ENV=Production`, `curl :5200/alive` | ✅ 404, no `[GIN-debug]` output |
| 10 | admin while store runs, `curl :5194/alive` | ✅ 200, no migration lines |
| 11 | store started twice | ✅ `listen :5200: ... address already in use`, exit 1 |
| 12 | `DATABASE_URL=` + bad `APP_ENV` | ✅ both problems listed, exit 1 |
| 13 | Postgres stopped | ✅ `ping database: ... connection refused`, exit 1, no hang |
| 14 | SIGINT | ✅ `shutting down` → `stopped` for both binaries |
| 15 | schema | ✅ 6 tables + `goose_db_version`, 4 CASCADE FKs, none on `orders.user_id`, 6 indexes |
| 16 | `make check` | ✅ gofmt, vet, all tests with `-race` |

Not committed yet. When you're happy: `git add -A && git commit -m "feat: gin skeleton, middleware, schema"`.

---

## Self-check (ask me about any of these)

1. Why is `gin.Engine` passed to `http.Server` instead of calling `engine.Run()`?
2. What would break if `BaseContext` returned the signal context?
3. Why must AccessLog sit outside Recovery, and ErrorHandler inside it?
4. Why does `mapError` live in `storeapi` and not in `httpx`?
5. Why does Recovery re-panic with `http.ErrAbortHandler` after a partial write, instead of writing the 500?
6. Why is the request ID put in `c.Request.Context()` and not only `c.Set`?
7. Why can't gin register `/*filepath` next to `/api/v1/...`, and what does `NoRoute` do instead?
8. Why is the AccessLog line written in a `defer`?

## Before Day 2

- sqlc docs: "Getting started with PostgreSQL", "Query annotations", `sqlc.narg`, `sqlc.embed`, "Overriding types"
- gin docs: "Model binding and validation"; skim the go-playground/validator tag list
