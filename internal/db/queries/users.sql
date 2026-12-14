-- Identity (Day 3). Lookups use the normalized (upper-cased) columns, like ASP.NET Identity.

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1;

-- name: GetUserByNormalizedUserName :one
SELECT * FROM users
WHERE normalized_user_name = $1;

-- normalized_email is not unique (same as Identity), so take the first match.
-- name: GetUserByNormalizedEmail :one
SELECT * FROM users
WHERE normalized_email = $1
LIMIT 1;

-- name: CreateUser :exec
INSERT INTO users (
    id, full_name, user_name, normalized_user_name, email, normalized_email,
    email_confirmed, password_hash, security_stamp, concurrency_stamp
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
);

-- name: UpdateUserFullName :execrows
UPDATE users
SET full_name = $2, concurrency_stamp = $3
WHERE id = $1;
