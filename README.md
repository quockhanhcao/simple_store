# simple_store

A Go port of SimpleStore: gin + sqlc + pgx, in a simple layered architecture.

## Running

```sh
cp .env.example .env
make db-up        # Postgres :5432 + pgweb http://localhost:8081
make run-store    # :5200, migrates the schema on startup
make run-admin    # :5194, never migrates
make check        # gofmt + vet + tests with -race
```

## Layer rules (check every change against this table)

| Layer | Knows about | Must NOT know about |
|---|---|---|
| `storeapi`/`adminapi` (handlers) | gin, its own DTOs, the service **interfaces** it declares | sqlc, pgx, SQL |
| `catalog`/`cart`/... (services) | `context.Context`, domain models, a **repository interface it declares**, sentinel errors | gin, `http`, JSON tags, cookies |
| `db/sqlc` (repository) | SQL, pgx | everything above |
| `cmd/*` | everything, because it wires it all together | business logic |

Consequences:

1. Interfaces are declared by the consumer.
2. Three model types, two conversions: sqlc row → domain model (service), domain model → DTO (handler).
3. Errors flow up as values; only `httpx.ErrorHandler` maps them to HTTP.
4. The service owns the transaction.
5. HTTP-only state (session, cookies) stays in the handler layer.
6. Wiring is manual and lives in `main`. No DI container, no globals.
