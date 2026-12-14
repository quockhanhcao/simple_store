# Day 2: sqlc, seeding, the catalog end to end, the cart

Goal: the first vertical slice through all three layers (catalog: handler → service → sqlc), idempotent seeding, one shared request binder (400/413/422), and the session-backed cart.

The day is split into 9 rounds. After each round the code builds, `make check` passes, and its section below is filled in.

Every step lists **what we need**, **where it is**, **what to read**, and **how to check it**.

**Changes from the master plan, decided up front**
- Seed data follows the C# `DbSeeder.cs`. The book is "ASP.NET Core in Action", not v0's renamed one.
- Passwords use **argon2id** (best practice), not C#'s PBKDF2 Identity v3 format.
- Money in responses is `httpx.Money` (always 2 decimals, a bare JSON number) instead of the global `decimal.MarshalJSONWithoutQuotes` flag.
- The cart's session JSON codec lives in `storeapi`, because the session is HTTP state and services carry no JSON tags.

---

## Step 1: sqlc setup and every query

**What we need**
- `sqlc.yaml` that reads the goose migrations as the schema (sqlc ignores the `-- +goose Down` parts) and the queries from `internal/db/queries`, and generates package `sqlcdb` into `internal/db/sqlc`.
- Generator options, each with a reason:
  - `sql_package: pgx/v5`: native pgx, no `database/sql`.
  - `emit_json_tags: false`: JSON tags belong on handler DTOs only (layer rule 2).
  - `emit_empty_slices: true`: a `:many` query with no rows returns `[]`, not `nil`.
  - `emit_pointers_for_null_types: true`: a nullable `text` becomes `*string` instead of `pgtype.Text`.
- Type overrides:
  - `numeric` → `decimal.Decimal` (and nullable → `decimal.NullDecimal`). Money is never `float64`.
  - `timestamptz` → `time.Time` (and nullable → `*time.Time`). The `db_type` is just `timestamptz`; `pg_catalog.timestamptz` doesn't match.
  - `rename: image_url: ImageURL`, for Go acronym naming.
- **All** the queries for the whole contract, written now so the data layer can be reviewed as one piece:

| File | Queries | Used on |
|---|---|---|
| `catalog.sql` | ListCategories, ListProducts, GetProduct | Day 2 |
| `seed.sql` | AcquireSeedLock, AnyCategories, AnyProducts, SeedCategory, GetCategoryIDByName, SeedProduct | Day 2 |
| `users.sql` | GetUserByID, GetUserByNormalizedUserName, GetUserByNormalizedEmail, CreateUser, UpdateUserFullName | Day 2 (seed), Day 3 |
| `orders.sql` | CreateOrder, CreateOrderItems (`:copyfrom`), ListOrdersByUser, GetOrderForUser, ListOrderItemsByOrderIDs | Day 4 |
| `passkeys.sql` | ListPasskeysByUser, GetPasskey, CreatePasskey, UpdatePasskeyData, DeletePasskey | Day 6 |
| `admin.sql` | 7 dashboard queries, category/product CRUD, order list + status, customer list, full name, lockout | Day 5 |

- Query patterns worth knowing:
  - **`sqlc.narg('x')::int IS NULL OR col = sqlc.narg('x')::int`**: an optional filter. `narg` = nullable arg, so Go gets `*int32`; `nil` means "no filter". The `::int` cast tells sqlc the type.
  - **`sqlc.embed(p), sqlc.embed(c)`**: the row struct is `{Product Product; Category Category}`, reusing the model structs instead of a flat list of `ProductName`, `CategoryName`, … columns.
  - **`LIKE … ESCAPE '\'`**: the service escapes `\ % _` in the search text, so a user typing `%` searches for a literal percent sign.
  - **`= ANY(sqlc.arg('order_ids')::int[])`**: loads the items of many orders in one query. That's the N+1 fix for Day 4 (1 query for orders + 1 for all items, instead of 1 + N).
  - **`:copyfrom`**: bulk insert with Postgres COPY, one round-trip for all order items.
  - **`:execrows`**: returns the affected row count, so a service can tell "updated" from "no such row" without a second query.
  - **`:one … RETURNING id`**: insert and get the generated identity in one statement.
  - **`LEFT JOIN users`** in `AdminListOrders`: `orders.user_id` has no FK, so the user may be missing. The label falls back FullName → Email → UserId with `COALESCE(NULLIF(btrim(...), ''), ...)`.
  - **`pg_advisory_xact_lock`**: if two store instances start together, the second waits for the first to finish seeding. The lock is released at COMMIT or ROLLBACK.
- Make targets: `make sqlc` (generate) and `make sqlc-check` (`sqlc diff` fails if the generated code is stale; `sqlc vet` runs sqlc's lint rules).
- Dependency: `github.com/shopspring/decimal`.

**Where:** [sqlc.yaml](../sqlc.yaml), [internal/db/queries/](../internal/db/queries/), generated [internal/db/sqlc/](../internal/db/sqlc/) (never edit by hand), [Makefile](../Makefile)

**Read**
- sqlc docs: "Getting started with PostgreSQL", "Query annotations" (`:one :many :exec :execrows :copyfrom`), "Macros" (`sqlc.arg`, `sqlc.narg`, `sqlc.embed`), "Overriding types", "Configuration" (`emit_*` options, `rename`)
- Postgres docs: "Pattern Matching" (`LIKE` and `ESCAPE`), "Advisory Locks", `= ANY(array)`
- Open `internal/db/sqlc/catalog.sql.go` and compare `ListProductsRow` with the SQL: that's what `sqlc.embed` produces.

**Check**
- `make sqlc && go build ./...`
- `make sqlc-check`: no diff.
- `make check`: still green.
- The tricky queries (`ListProducts` with NULL filters, `AdminListOrders`, `= ANY`, `SumOrderTotals`) were run by hand in psql against the migrated database, and all execute.
