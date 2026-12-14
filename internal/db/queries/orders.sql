-- Storefront orders (Day 4). Every read filters by user_id: another user's order is "not found".

-- name: CreateOrder :one
INSERT INTO orders (user_id, order_date, total_amount, status, shipping_address)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- Bulk insert with the Postgres COPY protocol (one round-trip for all items).
-- name: CreateOrderItems :copyfrom
INSERT INTO order_items (order_id, product_id, quantity, unit_price)
VALUES ($1, $2, $3, $4);

-- name: ListOrdersByUser :many
SELECT * FROM orders
WHERE user_id = $1
ORDER BY order_date DESC;

-- name: GetOrderForUser :one
SELECT * FROM orders
WHERE id = $1 AND user_id = $2;

-- Items for many orders in ONE query (avoids N+1: one query per order).
-- name: ListOrderItemsByOrderIDs :many
SELECT sqlc.embed(oi), sqlc.embed(p)
FROM order_items oi
JOIN products p ON p.id = oi.product_id
WHERE oi.order_id = ANY(sqlc.arg('order_ids')::int[])
ORDER BY oi.order_id, oi.id;
