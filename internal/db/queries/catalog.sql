-- Storefront catalog (C# CatalogService). No ORDER BY anywhere, like the source.

-- name: ListCategories :many
SELECT id, name, description
FROM categories;

-- ListProducts: both filters are optional (NULL = no filter).
-- search arrives already escaped and wrapped in %...% by catalog.Service, so a
-- literal % or _ typed by the user is matched literally (ESCAPE '\').
-- name: ListProducts :many
SELECT sqlc.embed(p), sqlc.embed(c)
FROM products p
JOIN categories c ON c.id = p.category_id
WHERE (sqlc.narg('category_id')::int IS NULL OR p.category_id = sqlc.narg('category_id')::int)
  AND (sqlc.narg('search')::text IS NULL
       OR p.name LIKE sqlc.narg('search')::text ESCAPE '\'
       OR p.description LIKE sqlc.narg('search')::text ESCAPE '\');

-- name: GetProduct :one
SELECT sqlc.embed(p), sqlc.embed(c)
FROM products p
JOIN categories c ON c.id = p.category_id
WHERE p.id = $1;
