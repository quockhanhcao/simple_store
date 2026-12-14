-- Admin dashboard (Day 5). Mirrors the Blazor pages, including the 7 separate dashboard queries.

-- ---------- Dashboard ----------

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: CountCategories :one
SELECT count(*) FROM categories;

-- name: CountProducts :one
SELECT count(*) FROM products;

-- name: CountOrders :one
SELECT count(*) FROM orders;

-- name: CountOrdersByStatus :one
SELECT count(*) FROM orders
WHERE status = $1;

-- name: SumOrderTotals :one
SELECT COALESCE(SUM(total_amount), 0)::numeric(18, 2) AS total
FROM orders;

-- ---------- Categories ----------

-- name: AdminListCategories :many
SELECT c.id, c.name, c.description, count(p.id) AS product_count
FROM categories c
LEFT JOIN products p ON p.category_id = c.id
GROUP BY c.id
ORDER BY c.name;

-- name: AdminCreateCategory :one
INSERT INTO categories (name, description)
VALUES ($1, $2)
RETURNING id;

-- name: AdminUpdateCategory :execrows
UPDATE categories
SET name = $2, description = $3
WHERE id = $1;

-- name: AdminCategoryProductCount :one
SELECT count(*) FROM products
WHERE category_id = $1;

-- name: AdminDeleteCategory :execrows
DELETE FROM categories
WHERE id = $1;

-- ---------- Products ----------

-- name: AdminListProducts :many
SELECT p.id, p.name, p.description, p.price, p.stock, p.image_url, p.category_id,
       c.name AS category_name
FROM products p
JOIN categories c ON c.id = p.category_id
ORDER BY p.name;

-- name: AdminCreateProduct :one
INSERT INTO products (name, description, price, stock, image_url, category_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id;

-- name: AdminUpdateProduct :execrows
UPDATE products
SET name = $2, description = $3, price = $4, stock = $5, image_url = $6, category_id = $7
WHERE id = $1;

-- Cascades to order_items (FK ON DELETE CASCADE, backlog #5).
-- name: AdminDeleteProduct :execrows
DELETE FROM products
WHERE id = $1;

-- ---------- Orders ----------

-- customer_label: FullName -> Email -> UserId, like the Blazor page.
-- LEFT JOIN because orders.user_id has no FK (the user may not exist).
-- name: AdminListOrders :many
SELECT o.id, o.user_id, o.order_date, o.total_amount, o.shipping_address, o.status,
       COALESCE(NULLIF(btrim(u.full_name), ''), u.email, o.user_id)::text AS customer_label,
       COALESCE((SELECT SUM(oi.quantity) FROM order_items oi WHERE oi.order_id = o.id), 0)::int AS item_count
FROM orders o
LEFT JOIN users u ON u.id = o.user_id
ORDER BY o.order_date DESC;

-- name: AdminUpdateOrderStatus :execrows
UPDATE orders
SET status = $2
WHERE id = $1;

-- ---------- Customers ----------

-- name: AdminListCustomers :many
SELECT u.id, u.full_name, u.email, u.phone_number, u.lockout_end,
       (SELECT count(*) FROM orders o WHERE o.user_id = u.id) AS order_count
FROM users u
ORDER BY u.email;

-- name: AdminUpdateCustomerFullName :one
UPDATE users
SET full_name = $2
WHERE id = $1
RETURNING email;

-- lockout_end NULL = unlocked; now()+100y = locked (Identity's "lock forever").
-- name: AdminSetLockoutEnd :one
UPDATE users
SET lockout_end = $2
WHERE id = $1
RETURNING email;
