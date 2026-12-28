# Day 2: sqlc, seeding, the catalog end to end, the cart

Goal: the first vertical slice through all three layers (catalog: handler → service → sqlc), idempotent seeding, one shared request binder (400/413/422), and the session-backed cart.

The day is split into 9 rounds. After each round the code builds, `make check` passes, and its section below is filled in.

Every step lists **what we need**, **where it is**, **what to read**, and **how to check it**.

**Changes from the master plan, decided up front**
- Seed data follows the C# `DbSeeder.cs`. The book is "ASP.NET Core in Action", not v0's renamed one.
- Passwords use **argon2id** (best practice), not C#'s PBKDF2 Identity v3 format.
- Money in responses is `httpx.Money` (always 2 decimals, a bare JSON number) instead of the global `decimal.MarshalJSONWithoutQuotes` flag.
- The cart's session JSON codec lives in `storeapi`, because the session is HTTP state and services carry no JSON tags.
- `httpx.BindJSON` runs its own `json.Decoder` with `DisallowUnknownFields` instead of setting gin's global `binding.EnableDecoderDisallowUnknownFields`. That way it can also reject trailing data. (Decided in Step 5.)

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

---

## Step 2: `db.MapError` and password hashing

**What we need**
- **`db.ErrNotFound` / `db.ErrDuplicate`**: sentinels so services can say `errors.Is(err, db.ErrNotFound)` without importing pgx. The driver stays inside the data layer.
- **`db.MapError(err)`**:
  - `pgx.ErrNoRows` → `ErrNotFound`.
  - `*pgconn.PgError` with SQLSTATE `23505` (unique violation) → `ErrDuplicate`.
  - Anything else is returned unchanged, and `nil` stays `nil`.
  - It wraps with `fmt.Errorf("%w: %w", sentinel, err)`. Since Go 1.20 an error can wrap **two** errors, so `errors.Is(err, db.ErrDuplicate)` is true **and** `errors.As(err, &pgErr)` still reaches the constraint name. The log line keeps the real cause.
- **`identity.HashPassword` / `VerifyPassword`**: argon2id, stored as a PHC string:
  `$argon2id$v=19$m=65536,t=3,p=4$<salt b64>$<key b64>`
  - Defaults: RFC 9106 §4's second recommended option (64 MiB, t=3, p=4), a 16-byte random salt and a 32-byte key.
  - **The parameters travel with the hash.** Verify uses the stored `m,t,p`, salt length and key length, not the current defaults. That means the defaults can be raised later and old hashes still verify. A test hashes with cheap parameters to prove it.
  - **Parse strictly and with bounds.** A hash comes from the database, so treat it as input. Without an upper bound, a tampered row with `m=4194304` would make a single login allocate 4 GiB. The limits are m ≤ 256 MiB, t ≤ 10, 1 ≤ p ≤ 16, m ≥ 8·p (an argon2 rule), a salt of 8–64 bytes and a key of 16–64 bytes. Fields must appear in the exact order with nothing extra, and base64 must be unpadded and strict.
  - **Constant-time compare** (`subtle.ConstantTimeCompare`): `bytes.Equal` returns at the first differing byte, which leaks timing.
  - Results: a wrong password is `(false, nil)`. A malformed hash is `(false, err)` wrapping `ErrInvalidHash`. The service will treat both as "invalid credentials" but log the second, since it means bad data.
- **`identity.NewSecurityStamp()`**: base32 of 20 random bytes (32 characters, no padding), like ASP.NET Identity. Day 3 puts it in the auth ticket. Changing the stamp invalidates old cookies.
- **Why argon2id and not C#'s PBKDF2**: argon2id is memory-hard, so GPU and ASIC attacks cost far more. It is OWASP's first choice. The C# Identity v3 byte format would only matter if we had to read hashes from the old database, and we don't (decided in the plan).
- Dependency: `golang.org/x/crypto` moves from indirect to direct.

**Where:** [internal/db/errors.go](../internal/db/errors.go), [internal/db/errors_test.go](../internal/db/errors_test.go), [internal/identity/password.go](../internal/identity/password.go), [internal/identity/password_test.go](../internal/identity/password_test.go)

**Read**
- Go blog "Working with Errors in Go 1.13", plus the Go 1.20 release notes on multiple `%w`. `errors.Is` / `errors.As` walk both branches.
- Postgres appendix "PostgreSQL Error Codes" (class 23: integrity constraint violation).
- RFC 9106 §4 "Parameter Choice"; OWASP Password Storage Cheat Sheet (argon2id section).
- The PHC string format spec (`github.com/P-H-C/phc-string-format`).
- `golang.org/x/crypto/argon2` docs: `IDKey`, and why memory is in KiB.
- `crypto/subtle.ConstantTimeCompare`.

**Check**
- `go test -race ./internal/db/ ./internal/identity/ -v`:
  - `TestMapError`: nil, no rows (plain and wrapped), unique violation (plain and wrapped), other errors passed through.
  - `TestMapErrorKeepsPgError`: `errors.As` still finds the constraint name.
  - `TestHashAndVerify`: a round trip, a wrong password, a different case, an empty password, a trailing space.
  - `TestHashUsesRandomSalt`: two hashes of the same password differ.
  - `TestVerifyReadsParamsFromHash`: cheap stored parameters still verify.
  - `TestVerifyRejectsMalformedHashes`: argon2i/argon2d/bcrypt/C# v3 shapes, a wrong version, missing or extra fields, reordered parameters, overflowing or oversized values (`m=4194304` is refused instantly and never allocated), a short salt or key, padded base64.
  - `TestNewSecurityStamp`: 32 characters, no `=`, random.
- `make check`: green. The identity tests take about 2 s under `-race`, because each real hash uses 64 MiB.

---

## Step 3: idempotent seeding

**What we need**
- **`db.Seed(ctx, pool, logger, hashPassword, newSecurityStamp)`**, called by `cmd/store` right after `db.Migrate` and on every startup. Only the store seeds; the admin binary doesn't (as in C#, where only Web calls `DbSeeder`).
- **Each part is skipped if it already exists**, so running it again is a no-op:
  - categories: only if the table is empty (`AnyCategories`)
  - products: only if the table is empty (`AnyProducts`)
  - demo user: only if no user has `DEMO@SIMPLESTORE.LOCAL` as normalized email
- **The data is copied from C# `DbSeeder.cs`**: 4 categories, 10 products, in the same order, with the same image paths. On a fresh database the ids are 1..4 and 1..10.
  - Prices are written as strings and parsed with `decimal.RequireFromString`. A float literal like `199.99` can't be stored exactly in binary.
  - Products find their category **by name** (`GetCategoryIDByName`), not by the id we got back when inserting categories. The categories may come from an earlier run, as in C#'s `Categories.FirstAsync(c => c.Name == ...)`.
- **Demo user**: `demo@simplestore.local` / `Demo123!`, full name "Demo User", `EmailConfirmed = true`.
  - The user name is the email, and both are normalized with `strings.ToUpper` (Identity's `ToUpperInvariant`).
  - The id and concurrency stamp are UUID v4 (Identity uses `Guid.NewGuid().ToString()`). Go 1.27 has a standard-library `uuid` package, so no new dependency.
  - The password is hashed only when the user is actually inserted. argon2id costs 64 MiB per hash, and we don't want to pay that on every startup.
- **Concurrency: one transaction plus `pg_advisory_xact_lock`**:
  - "check, then insert" is a race. Two stores starting together could both see empty tables and insert twice.
  - The first statement in the transaction takes the advisory lock, so a second seeder **blocks** there.
  - When the first commits, the second goes on, sees the committed rows (READ COMMITTED takes a new snapshot per statement), and skips everything.
  - The `xact` variant releases the lock automatically at COMMIT or ROLLBACK, even if the process crashes. Nothing to unlock by hand.
  - `defer tx.Rollback(ctx)` does nothing after a successful Commit, and on any error it undoes partial work. Seeding is all or nothing.
- **Why the password functions are parameters** (`func(string) (string, error)` and `func() (string, error)`): `identity` will import `db` (sentinels, sqlc), so `db` can't import `identity` without an import cycle. The bottom layer gets the behaviour passed in, and `cmd/store` (the composition root) wires `identity.HashPassword` and `identity.NewSecurityStamp`.
  - The plan passed only `hashPassword`. The security stamp is passed the same way, so the stamp format lives in one place.

**Where:** [internal/db/seed.go](../internal/db/seed.go), [internal/db/seed_test.go](../internal/db/seed_test.go), [cmd/store/main.go](../cmd/store/main.go)

**Read**
- The C# original: `src/SimpleStore.Data/DbSeeder.cs` in the old repo.
- Postgres docs: "Advisory Locks" (session vs transaction level), `pg_advisory_xact_lock`, "Transaction Isolation" (Read Committed).
- pgx: `pool.Begin`, `pgx.Tx`, and sqlc's `New(tx)` (the generated `DBTX` interface accepts a pool or a transaction).
- Go 1.27 `uuid` package docs: `NewV4` vs `NewV7`.

**Check**
- `go test ./internal/db/`: `TestSeedData` checks the static tables (4 / 10, no duplicates, every product's category exists, prices parse with ≤ 2 decimals, stock > 0).
- `make db-reset`, then start the store, stop it, and start it again. The first run logs `categories inserted count=4`, `products inserted count=10`, `demo user created`. With `LOG_LEVEL=debug`, the second run logs three `… exists, skipping` lines.
- `make db-psql`:
  ```sql
  SELECT (SELECT count(*) FROM categories), (SELECT count(*) FROM products), (SELECT count(*) FROM users);
  -- 4 | 10 | 1
  SELECT user_name, normalized_email, email_confirmed, left(password_hash, 31) FROM users;
  -- demo@simplestore.local | DEMO@SIMPLESTORE.LOCAL | t | $argon2id$v=19$m=65536,t=3,p=4$
  ```
- The lock, tested for real: empty the tables, hold the lock in psql
  (`BEGIN; SELECT pg_advisory_xact_lock(7243001); SELECT pg_sleep(3); COMMIT;`),
  and start two stores while it's held. Both wait. When psql commits, one inserts and the other logs "exists, skipping". The result is still 4 / 10 / 1, with product ids 1..10.
- `make check`: green.

---

## Step 4: the catalog service

**What we need**
- A service package with the C# `CatalogService` rules and **no** HTTP, gin or JSON. This is the reference slice: every later service (cart, identity, order, admin) copies its shape.
- **`model.go`**: `Category`, `Product` (with `CategoryID` **and** `Category CategoryRef{ID, Name}`, matching the API contract `categoryId` + `category:{id,name}`), and `Filter{CategoryID *int32; Search string}`. There are no JSON tags, because the handler's DTOs own the wire format.
- **`errors.go`**: `ErrProductNotFound`. `storeapi` maps it to 404 in Step 6.
- **`service.go`**:
  - **`Repository` interface declared by the consumer.** It lists just the three sqlc methods the service uses, and `*sqlcdb.Queries` satisfies it without any adapter. The service doesn't know about pools or transactions, and tests pass a fake. A compile-time line `var _ Repository = (*sqlcdb.Queries)(nil)` in the test fails the build if regenerated sqlc code stops matching.
  - **`ListProducts(ctx, Filter)`**: the search rule lives **here**, because it is a business rule and not SQL or HTTP:
    - C# says `if (!string.IsNullOrWhiteSpace(searchTerm)) … Name.Contains(searchTerm) || Description.Contains(searchTerm)`.
    - So a blank or whitespace-only search means **no filter** (`nil` → `sqlc.narg` is NULL).
    - Any other search is used **as typed, untrimmed**: `" Watch "` searches for the spaces too.
    - `Contains` is a **literal** substring, but in `LIKE`, `%` and `_` are wildcards. So we escape `\` → `\\`, `%` → `\%`, `_` → `\_`, wrap the result in `%…%`, and the query says `ESCAPE '\'`. `strings.NewReplacer` does all three in **one pass**, so the backslashes it adds are never escaped again.
    - Case-sensitive, like Npgsql's translation of `Contains` (`LIKE`, not `ILIKE`).
  - **`GetProduct`**: `db.MapError` and then `errors.Is(err, db.ErrNotFound)` → `ErrProductNotFound`. Any other error is wrapped with context and passed on unchanged (it becomes a 500 in the handler).
  - **Row → model** (`toProduct`): the `sqlc.embed` row `{Product, Category}` becomes one `Product`. The category's description isn't copied, because the contract doesn't expose it.
  - Lists are built with `make([]T, len(rows))`, so an empty result is `[]` and never `nil`. JSON would turn `nil` into `null`.

**Where:** [internal/catalog/model.go](../internal/catalog/model.go), [internal/catalog/errors.go](../internal/catalog/errors.go), [internal/catalog/service.go](../internal/catalog/service.go), [internal/catalog/service_test.go](../internal/catalog/service_test.go)

**Read**
- Go wiki "CodeReviewComments" → *Interfaces*: "Go interfaces generally belong in the package that uses values of the interface type."
- Postgres "Pattern Matching" → `LIKE` and the `ESCAPE` clause.
- `strings.NewReplacer` docs: replacements happen in one pass, in argument order, without overlapping.
- The C# original: `src/SimpleStore.Web/Services/CatalogService.cs`.
- `shopspring/decimal`: why to compare with `Equal` and not `==` (the test helper `equalProduct` shows it).

**Check**
- `go test -race ./internal/catalog/ -v`:
  - `TestListProductsSearchPattern`: empty, spaces, tabs → nil; `Smart` → `%Smart%`; `" Watch "` kept untrimmed; `%`, `_`, `\` and `\%` escaped; lowercase kept as typed.
  - `TestListProductsPassesCategoryID`: nil passes as nil, 3 passes as 3.
  - `TestListProductsMapsRows`: an embed row becomes a model with `CategoryRef`.
  - `TestListsAreNeverNil`: a nil repo slice comes back as `[]`.
  - `TestGetProduct`: found; `pgx.ErrNoRows` (plain or wrapped) → `ErrProductNotFound`; any other error passes through and is **not** turned into not-found.
  - `TestListErrorsPassThrough`.
- The patterns the service builds, run against the seeded database (`make db-psql`):
  ```sql
  SELECT count(*) FROM products WHERE name LIKE '%Smart%' ESCAPE '\' OR description LIKE '%Smart%' ESCAPE '\';  -- 2
  -- '%\%%' → 0 (no literal percent)   '%\_%' → 0   '% Watch%' → 1   '%T-Shirt%' → 1
  ```
- `make check`: green.

---

## Step 5: the shared binder (`httpx.Bind*`) and `httpx.Money`

**What we need**
- **One way to read a request**, used by every handler in both APIs:
  ```go
  var req registerRequest
  if err := httpx.BindJSON(c, &req); err != nil {
      httpx.Abort(c, err)
      return
  }
  ```
  `BindJSON`, `BindQuery` (`form` tags) and `BindURI` (`uri` tags) always return an `*APIError` that's ready for the client, so the handler never decides a status. The one exception is a programming mistake (dst isn't a pointer to a struct). That stays a plain error, so `ErrorHandler` turns it into a 500 and logs it.
- **Why not `c.ShouldBindJSON`?** Its error is a raw `validator.ValidationErrors`, json or strconv error, so every handler would have to sort it out. Also, gin's JSON decoder accepts `{"a":1} junk`, because `Decode` stops after the first value.
- **`BindJSON` steps**
  1. A missing or empty body → 400 "The request body is empty.".
  2. Our own `json.NewDecoder` with `DisallowUnknownFields()`. This is a **local** setting. gin's `binding.EnableDecoderDisallowUnknownFields` is a package global that would change every gin JSON bind in the process.
  3. A second `Decode` must return `io.EOF`. Anything else means trailing data → 400. If that trailing read hits the size limit, the answer is 413.
  4. `binding.Validator.ValidateStruct(dst)`: the same validator engine gin uses, so `binding:"..."` tags work the same everywhere.
- **Error → response** (`bindError`, checked in this order):

  | Error | Status / code | Message / fields |
  |---|---|---|
  | `validator.ValidationErrors` | 422 `validation_failed` | "One or more validation errors occurred." + one message per field |
  | `*validator.InvalidValidationError`, `*json.InvalidUnmarshalError` | 500 (our bug) | the generic internal message |
  | `*http.MaxBytesError` (from `MaxBody`) | 413 `payload_too_large` | "The request body is too large." |
  | `io.EOF` | 400 `bad_request` | "The request body is empty." |
  | `*json.SyntaxError`, `io.ErrUnexpectedEOF` | 400 | "The request body is not valid JSON." |
  | `*json.UnmarshalTypeError` with a field | 400 | `fields: {"items[0].quantity": "The value is not valid."}` |
  | `json: unknown field "x"` | 400 | `fields: {"x": "This field is not allowed."}` |
  | anything else (`strconv.NumError` from `?categoryId=abc` or `/products/abc`, a top-level type error, …) | 400 | "The request contains a value that is not valid." |

  - `payload_too_large` is a new `code`. The master plan's list had no code for 413.
  - The 400 messages are written by us. The raw errors mention Go types (`cannot unmarshal string into Go struct field bindRegister.email of type string`), so they never reach the client.
  - The unknown-field error is a plain `errors.New` in encoding/json, with no type to match on. Its text (`json: unknown field "x"`) is the only handle, and a test pins it.
- **Field keys are wire names.** `RegisterTagNameFunc(wireName)` makes the validator report `json`, else `form`, else `uri` names. `Namespace()` without its root gives `fullName`, `page` or `items[1].quantity`. encoding/json writes nested paths as `items.0.quantity`, so `jsonPath` rewrites them to the validator's `items[0].quantity` style. That way 400 and 422 name a field the same way.
- **Messages in C# DataAnnotations wording** (`fieldMessage`):

  | Tag | C# attribute | Message |
  |---|---|---|
  | `required`, `notblank` | `[Required]` | The {0} field is required. |
  | `email` | `[EmailAddress]` | The {0} field is not a valid e-mail address. |
  | `max` (string) | `[StringLength(100)]` | The field {0} must be a string with a maximum length of 100. |
  | `min=6,max=100` (string) | `[StringLength(100, MinimumLength = 6)]` | The field {0} must be a string with a minimum length of 6 and a maximum length of 100. |
  | `min`/`max`/`gte`/`lte` (numbers) | `[Range]` | The field {0} must be between 1 and 50. / at least 1 / at most 50 |
  | `eqfield=Password` | `[Compare]` | '{0}' and '{1}' do not match. |
  | `oneof=A B` | none | The field {0} must be one of: A, B. |
  | anything else | none | The field {0} is invalid. |

  - `{0}` is the `display:"Full name"` struct tag, like `[Display(Name = "Full name")]`. Without one it's the Go field name, as C# uses the property name ("The Email field is required.").
  - `msg_<tag>:"..."` overrides one rule's message, like C#'s `ErrorMessage =`. Day 3's register DTO uses `msg_eqfield:"The passwords don't match."`.
  - Range messages read **both** bounds from the `binding` tag, so `min=6,max=100` gives the single StringLength sentence whichever bound failed. The validator stops at the first failing tag per field, as C# shows the first failing attribute.
  - Only the first message per field is kept, because `fields` is a `map[string]string` in the contract.
- **`notblank` is registered** from `validator/v10/non-standard/validators`. C#'s `[Required]` rejects `""` **and** whitespace-only strings (`AllowEmptyStrings = false`). The built-in `required` only rejects `""`. So user-typed strings use `notblank` (with the same message).
- **The `required` and zero-value lesson.** `required` fails on `0`, `false` and `""`. So an id that may legitimately be 0 has no `binding:"required"` (`/products/0` → 404, not 422), an optional filter is a pointer (`*int32`), and a field with a default uses `omitempty` (`page=0` passes as "not sent").
- **`httpx.Money`**: `type Money decimal.Decimal`.
  - `MarshalJSON` → `StringFixed(2)`, written **without quotes**: `100` → `100.00`, `12.5` → `12.50`. It rounds half away from zero, but the DB's `numeric(18,2)` never has a third decimal anyway.
  - `UnmarshalJSON` accepts a JSON number only (admin product prices later). It rejects `"12.50"` as a string, because the contract says money is a number. `null` leaves the value unchanged, like encoding/json does for other types.
    - Known limit: encoding/json doesn't add the field path to an error returned by a custom `UnmarshalJSON`, so a string price gets the generic 400 without a `fields` entry.
  - A value receiver for `MarshalJSON` works for both `Money` and `*Money` fields. Use `m.Decimal()` to get the decimal back.

**Where:** [internal/httpx/bind.go](../internal/httpx/bind.go), [internal/httpx/bind_test.go](../internal/httpx/bind_test.go), [internal/httpx/money.go](../internal/httpx/money.go), [internal/httpx/money_test.go](../internal/httpx/money_test.go). `go.mod` now lists `go-playground/validator/v10` as a direct dependency.

**Read**
- gin docs: "Model binding and validation" (`ShouldBind*` vs `Bind*`, the `binding` tag).
- go-playground/validator: `FieldError` (`Tag`, `Param`, `Kind`, `Namespace` vs `StructNamespace`), `RegisterTagNameFunc`, and the baked-in tags list (`required`, `omitempty`, `dive`, `eqfield`, `oneof`).
- `encoding/json`: `Decoder.DisallowUnknownFields`, `Decoder.Decode` (one value per call), `SyntaxError`, `UnmarshalTypeError.Field`, `InvalidUnmarshalError`.
- `net/http`: `MaxBytesReader` and `MaxBytesError`.
- The C# originals: `Register.cshtml.cs`, `Login.cshtml.cs`, `Manage/Index.cshtml.cs` and `CheckoutViewModel.cs` (the attributes the table above copies). The .NET docs on `RequiredAttribute.AllowEmptyStrings`.

**Check**
- `go test -race ./internal/httpx/ -run 'Bind|WireName|RangeMessage|Money' -v`:
  - `TestBind` runs one table through a real gin engine with `ErrorHandler`:
    - 204 for valid bodies
    - 400 for an empty body, bad JSON, a wrong type (flat and nested key), a string price, an unknown field, a trailing value or junk, and a top-level array
    - 413 when too large, also in the trailing data
    - 422 for every message in the table above, including whitespace-only `fullName`, a 101-rune name (rune count, not bytes), `msg_eqfield`, the default `eqfield` wording with both display names, and `items[1].quantity`
    - 500 for a non-pointer dst
    - query: `?categoryId=abc` and overflow → 400, `page=0` with `omitempty` → OK, `page=51` → "between 1 and 50", `oneof`
    - URI: `/items/abc` → 400
  - `TestBindJSON_NoBody`, `TestWireName`, `TestRangeMessage`.
  - `TestMoneyMarshal` (`100` → `100.00`, rounding, negatives), `TestMoneyInStruct` (`{"price":19.90,"total":5.00,"none":null}`), `TestMoneyUnmarshal`, `TestMoneyUnmarshalNullKeepsValue`.
- `make check`: green.

---

## Step 6: the catalog routes

**What we need**
- **The handler layer of the reference slice**: bind → call the service with `c.Request.Context()` → map model → DTO → `c.JSON`. Errors only go to `httpx.Abort`, and `ErrorHandler` + `mapError` decide the status.
- **`dto.go`**: `categoryDTO`, `productDTO` and `categoryRefDTO` own the wire format (camelCase tags, `httpx.Money` for the price). `toCategoryDTOs` and `toProductDTOs` use `make([]T, len(in))`, so the JSON is `[]` even if a service ever returns a nil slice. The service already guarantees that, and the handler guarantees it again because the contract lives here.
- **`catalog.go`**:
  - **`catalogService` interface, declared by the consumer.** The handler needs three methods, and `*catalog.Service` fits as is. A compile-time `var _ catalogService = (*catalog.Service)(nil)` in the test keeps them in step.
  - `catalogHandler{svc}` with `register(g *gin.RouterGroup)`: `GET /categories`, `GET /products`, `GET /products/:id`.
  - `listProductsQuery` has `CategoryID *int32` (form `categoryId`) and `Search string` (form `search`). The pointer is what makes "no filter" different from 0.
  - `productURI` has `ID int32` (uri `id`) with **no** `binding:"required"`. `required` fails on 0, so `/products/0` would be a 422. C# gives a 404 (no product has id 0), and so do we.
- **The empty `categoryId` quirk** (checked in gin 1.12's `binding/form_mapping.go`):
  - gin **trims** the value (`strings.TrimSpace`) and then turns an empty int into `"0"`. So `?categoryId=` and `?categoryId=%20` both bind as a **pointer to 0**, which would filter on category 0 and return `[]`.
  - C# model binding makes an empty value `null` for an `int?`, which means "no filter".
  - So the handler sets `CategoryID = nil` when `strings.TrimSpace(c.Query("categoryId")) == ""`. `?categoryId=0` stays a real filter on 0 (→ `[]`), as in C#.
  - Because of the trimming, `?categoryId=%203%20` is 3, as C#'s `Int32Converter` would parse it.
  - `?categoryId=abc` and overflow (`3000000000` doesn't fit in `int32`) are `strconv.NumError`s → 400 from the binder. The service is never called.
- **`mapError`**: `catalog.ErrProductNotFound` → `httpx.ErrNotFound` (404, `not_found`). Every service sentinel added later gets a `case` here. Anything unknown returns `nil`, so it becomes a 500 and its text stays in the log.
- **`NewRouter(logger, cfg, Deps)`**: `Deps{Catalog catalogService}` holds the services. `cmd/store` is the composition root: `sqlcdb.New(pool)` → `catalog.NewService(queries)` → `Deps`. Tests pass a fake. `router_test.go` passes `Deps{Catalog: &fakeCatalog{}}`.

**Where:** [internal/storeapi/dto.go](../internal/storeapi/dto.go), [internal/storeapi/catalog.go](../internal/storeapi/catalog.go), [internal/storeapi/catalog_test.go](../internal/storeapi/catalog_test.go), [internal/storeapi/router.go](../internal/storeapi/router.go), [internal/storeapi/router_test.go](../internal/storeapi/router_test.go), [cmd/store/main.go](../cmd/store/main.go)

**Read**
- gin docs: "Bind Query String or Post Data" and "Bind Uri". gin source `binding/form_mapping.go` (`setByForm`, `setIntField`: the `TrimSpace` and `"" → "0"` lines).
- go-playground/validator: why `required` fails on the zero value.
- The C# originals: `CatalogController.cs` (`Index(int? categoryId, string? searchTerm)`, `Details(int id)` → `NotFound()`).
- `encoding/json`: a nil slice marshals to `null`, and an empty slice to `[]`.

**Check**
- `go test -race ./internal/storeapi/ -v`:
  - `TestListCategories`: the exact JSON.
  - `TestEmptyListsAreArrays`: a nil service slice → `[]` on both list routes.
  - `TestListProductsBody`: the exact JSON, with `"price":1299.99` and `"price":45.00` as numbers, `imageUrl`, `categoryId`, `category:{id,name}`.
  - `TestListProductsQuery`: what the service receives. No query → nil/""; `categoryId=3&search=Smart`; empty and blank `categoryId` → nil; `categoryId=0` → 0; `" Watch "` untrimmed; `%` as typed; trimmed `" 3 "` → 3; `abc` and overflow → 400 with the service not called.
  - `TestGetProduct`: 200; 999 → 404 `not_found`; 0 → 404, not 422; `abc` and overflow → 400 (service not called); a service error → 500 `internal` with no leak.
  - `TestListErrorsAre500`.
- Against the seeded database (`make db-up && make run-store`):
  ```sh
  B=localhost:5200/api/v1
  curl -s $B/categories | jq length                      # 4
  curl -s $B/products | jq length                        # 10
  curl -s "$B/products?search=Smart" | jq length         # 2  (Smartphone Pro, Smart Watch)
  curl -s "$B/products?search=%25" | jq length           # 0  (a literal %)
  curl -s "$B/products?search=%20" | jq length           # 10 (blank → no filter)
  curl -s "$B/products?categoryId=1" | jq length         # 4
  curl -s "$B/products?categoryId=" | jq length          # 10
  curl -si "$B/products?categoryId=abc"                  # 400 bad_request
  curl -si $B/products/abc                               # 400 bad_request
  curl -si $B/products/999                               # 404 {"error":{"code":"not_found",...}}
  curl -s $B/products/1                                  # "price":199.99, "category":{"id":1,"name":"Electronics"}
  ```
  All of these were run, and each gave the result shown.
- `make check`: green.

---

## Step 7: the cart domain

**What we need**
- The C# `CartService` rules with **no** session, HTTP or JSON. Like the master plan says, they come in two pieces: pure logic (`cart.Cart`) and the one rule that needs I/O (`cart.Service.Add`).
- **`cart.go`**:
  - `Item{ProductID, ProductName, UnitPrice, Quantity, ImageURL}` and `TotalPrice()` = UnitPrice × Quantity. It is computed every time, never stored, so it can't drift from the quantity.
  - `Cart` holds an **unexported** `items []Item`. **Value semantics:** `Add`, `Update` and `Remove` clone the slice and return a new `Cart`, and the receiver is never changed. `New(items...)` and `Items()` copy too. So a caller can't change a cart through a slice it got back, and two carts never share a backing array. The zero `Cart` is an empty cart, and `Items()` is never `nil`.
  - `Add(item)`: if the product is already in the cart, only `item.Quantity` is added. The line keeps its first name and price. Otherwise the item is appended. The quantity is **not checked** (0 and negative values go in as given). int32 overflow wraps, like C#'s unchecked `+=`.
  - `Update(id, qty)`: a quantity ≤ 0 removes the line, and an unknown id is a no-op (C# `UpdateQuantityAsync`).
  - `Remove(id)`: `slices.DeleteFunc`, the same as C#'s `RemoveAll`.
  - `Count()` is the **sum of the quantities**, not the number of lines. It's an `int64`, because C#'s LINQ `Sum` on `int` throws on overflow and a Go `int32` would wrap. `Total()` is the sum of `TotalPrice` in `decimal`.
- **`service.go`**:
  - `ProductLookup` interface, declared by the consumer: `GetProduct(ctx, id) (catalog.Product, error)`. `*catalog.Service` already fits it, so there's no new SQL and no adapter. `cart` depends on `catalog`'s model and sentinel, but never the other way round.
  - `Add(ctx, c, productID, qty) (Cart, error)`, with the three C# branches:
    - **Already in the cart:** add the quantity, with **no lookup**. So a product that was deleted or repriced since isn't noticed.
    - **`catalog.ErrProductNotFound`:** the cart comes back unchanged, and the error is **nil**. The handler still says "Item added to cart!".
    - **Otherwise:** a line is added at the product's **current** price. That price stays in the cart, and Day 4's checkout uses it (stale prices, quirk 2).
  - Any other lookup error is wrapped and returned, and becomes a 500.

**Where:** [internal/cart/cart.go](../internal/cart/cart.go), [internal/cart/service.go](../internal/cart/service.go), [internal/cart/cart_test.go](../internal/cart/cart_test.go), [internal/cart/service_test.go](../internal/cart/service_test.go)

**Read**
- The C# originals: `src/SimpleStore.Web/Services/CartService.cs` and `CartItem.cs`.
- The `slices` package docs: `Clone`, `IndexFunc`, `DeleteFunc`. `DeleteFunc` works in place, which is why it runs on a clone.
- Go blog "Go Slices: usage and internals": why `append` on a shared slice can write into another slice's array.
- C# spec, "checked and unchecked": `+=` on `int` wraps by default, but LINQ `Sum` is checked.

**Check**
- `go test -race ./internal/cart/ -v`:
  - `TestZeroValueIsEmpty`.
  - `TestAdd`: a new product goes last; an existing one adds to its quantity; 0 and negative quantities aren't checked; `MaxInt32 + 1` wraps.
  - `TestAddKeepsTheFirstPrice`.
  - `TestUpdate`: set, 0 and negative remove, an unknown id is a no-op (also with 0).
  - `TestRemove`, and `TestCountAndTotal`: 3 items (not 2 lines), `1389.99`, `3 × 0.10 = 0.30` exactly, no overflow at `2 × MaxInt32`.
  - `TestValueSemantics`: no operation changes the receiver, and writing through a result's array doesn't reach the original.
  - `TestServiceAddNewProduct` (one lookup, current price), `TestServiceAddExistingSkipsLookup` (a failing lookup is never called), `TestServiceAddMissingProduct` (unchanged, nil error), `TestServiceAddQuantityNotChecked`, `TestServiceAddLookupError` (wrapped, `errors.Is` works).
- `make check`: green.

---

## Step 8: cart routes and sessions

**What we need**
- **`github.com/alexedwards/scs/v2`** (v2.9.0), the session manager with its in-memory store.
- **`cartsession.go`**: all of the HTTP state lives here.
  - **`NewSessionManager(store)`** holds C#'s `AddSession` settings: `IdleTimeout` 30 min, cookie `session`, `HttpOnly`, `SameSite=Lax`, `Persist=false` (a browser-session cookie with no `Expires`/`Max-Age`). `nil` means scs's memstore. Two settings differ from C#:
    - scs needs an absolute `Lifetime`, and ASP.NET has none. It is set to 24 h, which only a session kept busy all day would ever hit.
    - `Secure` is false, because C#'s default is "same as request" and the dev server is plain http.
  - **`loadCart` / `saveCart`** store the cart as a JSON **string** under `shopping_cart`, the same as C#'s `session.SetString(CartKey, JsonSerializer.Serialize(items))`. `sessionCartItem` has PascalCase tags, because System.Text.Json's defaults keep property names. The computed `TotalPrice` is **written** too, as C# did, but on read it is **ignored**, and the total is recomputed from price × quantity.
  - A missing key, `[]` and `null` all load as an empty cart. Corrupt JSON is an error (a 500), because only we write that key.
- **`cart.go`** (handlers): `cartService` declared by the consumer, with only `Add`. `Update` and `Remove` are pure, so the handler calls them on the `cart.Cart` directly. The service never sees scs: the handler loads, calls, and saves.
  - `GET /cart` → `{items, count, total}`, with every amount as `httpx.Money`. It never writes the session, so a browser that only looks at its empty cart gets **no cookie**, as in C#.
  - `POST /cart/items` `{productId, quantity}`:
    - `Quantity *int32`, so that absent (or `null`) means 1 and `0` stays 0.
    - There are no binding rules: `{}` is product 0, which doesn't exist → nothing is added.
    - It always answers `{"message":"Item added to cart!"}`.
  - `PUT /cart/items/:productId` `{quantity}`: a missing `quantity` is 0 and **removes** the item, as C# binds a missing `int` as 0. Returns the cart.
  - `DELETE /cart/items/:productId` → the cart.
  - The URI id has no `required` (the Step 6 lesson). A non-int, overflow, an empty body, bad JSON or an unknown field are all 400 from the binder, and the session isn't touched.
  - The mutating routes save **even when nothing changed** (`change` helper), as C# called `SaveCartToSession` unconditionally.
- **`dto.go`**: `cartDTO` and `cartItemDTO` (camelCase, the contract in master plan §3), plus `toCartDTO`. `items` is `[]`, never `null`.
- **`router.go`**: `Deps` gains `Cart` and `Sessions`, and `NewRouter` returns **`deps.Sessions.LoadAndSave(r)`**. scs wraps the whole engine: it loads the session from the cookie before gin runs, puts it in `r.Context()`, and writes `Set-Cookie` when the response starts, but only if a handler changed the session. It also adds `Vary: Cookie`.
- **`cmd/store`**: `catalogSvc` is built once and used twice: by `Deps.Catalog` and by `cart.NewService(catalogSvc)`. The session manager is `storeapi.NewSessionManager(nil)`.
- **Tests**: `router_test.go` gains `newTestRouter(env, Deps)`. It fills in a fake catalog, the **real** `cart.Service` on top of it, and a fresh memstore per router, so tests never share sessions. The catalog tests now use it too. The cart tests drive the real scs through a small `client` that sends the `session` cookie back, like a browser.

**Where:** [internal/storeapi/cartsession.go](../internal/storeapi/cartsession.go), [internal/storeapi/cart.go](../internal/storeapi/cart.go), [internal/storeapi/dto.go](../internal/storeapi/dto.go), [internal/storeapi/router.go](../internal/storeapi/router.go), [internal/storeapi/cart_test.go](../internal/storeapi/cart_test.go), [internal/storeapi/cartsession_test.go](../internal/storeapi/cartsession_test.go), [internal/storeapi/router_test.go](../internal/storeapi/router_test.go), [cmd/store/main.go](../cmd/store/main.go)

**Read**
- scs README: "Configuring session behavior" (`IdleTimeout`, `Lifetime`, `Cookie.Persist`) and "Using with other routers". scs source: `LoadAndSave` and `sessionResponseWriter` in `session.go`. They show why the cookie has to be written before the first byte of the body.
- ASP.NET Core docs, "Session and state management": `IdleTimeout`, and that the session cookie is only sent once the session has been written.
- The C# originals: `CartController.cs` (`Add(int productId, int quantity = 1)`) and `Program.cs` (`AddSession`).
- MDN, `Set-Cookie`: what `HttpOnly`, `SameSite=Lax` and a cookie with no `Expires`/`Max-Age` mean.

**Check**
- `go test -race ./internal/storeapi/ -v`:
  - `TestCartFlow`: an empty GET sets no cookie; add (default 1), add 2, add to an existing line, add 999 ("added", nothing changes); the exact JSON with `count 5`, `total 3989.97`; PUT 5, PUT an unknown id, PUT 0 removes; DELETE an unknown id, then DELETE → empty.
  - `TestCartQuirks`: `{}` adds nothing; quantity 0 and -2 are stored; `null` means 1; a PUT with `{}` removes.
  - `TestCartSessionCookie`: `HttpOnly`, `SameSite=Lax`, `Path=/`, no `Max-Age`/`Expires`, `Vary: Cookie`.
  - `TestCartIsolationAndRestart`: a second browser has an empty cart, and a fresh memstore ignores the old cookie.
  - `TestCartBadRequests`: 10 cases → 400 `bad_request`, and none of them starts a session.
  - `TestCartLookupError`: 500 `internal` with no leak, and the cart unchanged. Adding to an existing line still works, because it does no lookup.
  - `TestNewSessionManager`, `TestSaveCartFormat` (the exact PascalCase JSON, `[]` for empty), `TestLoadCart` (no key, `[]`, `null`, C# JSON with a wrong `TotalPrice` that gets recomputed, corrupt → error), `TestCartRoundTrip`.
  - `TestRouter` now also checks that no non-cart route sets a cookie.
- Against the seeded database (`make db-up && make run-store`):
  ```sh
  B=localhost:5200/api/v1; J='-H Content-Type:application/json'; rm -f jar
  curl -s -c jar -b jar $B/cart                                        # {"items":[],"count":0,"total":0.00}, jar stays empty
  curl -si -c jar -b jar $J -d '{"productId":1}' $B/cart/items          # 200, Set-Cookie: session=…; Path=/; HttpOnly; SameSite=Lax
  curl -s -c jar -b jar $J -d '{"productId":3,"quantity":2}' $B/cart/items
  curl -s -c jar -b jar $J -d '{"productId":999}' $B/cart/items         # {"message":"Item added to cart!"} anyway
  curl -s -b jar $B/cart | jq '{count,total}'                           # 3, 3199.97 (199.99 + 2 × 1499.99)
  curl -s -b jar -c jar -X PUT $J -d '{"quantity":0}' $B/cart/items/1   # count 2, only product 3 left
  curl -s -b jar -c jar -X DELETE $B/cart/items/3                       # empty cart
  curl -s -o /dev/null -w '%{http_code}\n' -b jar -X PUT $J -d '{"quantity":1}' $B/cart/items/abc   # 400
  curl -s -b jar -c jar $J -d '{"productId":1}' $B/cart/items           # put something back, then restart the store
  curl -s -b jar $B/cart                                                # after the restart: empty, the memstore is gone
  ```
  All of these were run, and each gave the result shown.
- `make check`: green.
