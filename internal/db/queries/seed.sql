-- Startup seeding (cmd/store only). All run inside one transaction in db.Seed.

-- Serializes concurrent seeders (two store instances starting together).
-- The lock is released automatically at COMMIT/ROLLBACK.
-- name: AcquireSeedLock :exec
SELECT pg_advisory_xact_lock(7243001);

-- name: AnyCategories :one
SELECT EXISTS (SELECT 1 FROM categories);

-- name: AnyProducts :one
SELECT EXISTS (SELECT 1 FROM products);

-- name: SeedCategory :one
INSERT INTO categories (name, description)
VALUES ($1, $2)
RETURNING id;

-- name: GetCategoryIDByName :one
SELECT id FROM categories
WHERE name = $1
LIMIT 1;

-- name: SeedProduct :exec
INSERT INTO products (name, description, price, stock, image_url, category_id)
VALUES ($1, $2, $3, $4, $5, $6);
