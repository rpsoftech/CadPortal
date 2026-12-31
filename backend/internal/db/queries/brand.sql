-- name: ListBrandImages :many
SELECT kind, version FROM brand_images;

-- name: GetBrandImage :one
SELECT png, version FROM brand_images WHERE kind = $1;

-- name: PutBrandImage :exec
INSERT INTO brand_images (kind, png, version, updated_by) VALUES ($1, $2, $3, $4)
ON CONFLICT (kind) DO UPDATE SET png = EXCLUDED.png, version = EXCLUDED.version,
    updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: DeleteBrandImage :exec
DELETE FROM brand_images WHERE kind = $1;

-- name: OrderPrefix :one
-- Read after the counter row is locked, so a prefix saved at the same moment is either seen or waits.
SELECT coalesce((SELECT value FROM app_settings WHERE key = sqlc.arg('key')), sqlc.arg('fallback')::text)::text AS prefix;

-- name: LockOrderCounters :one
-- Holds back new orders of both kinds while a prefix changes. Each counter table has one row; without
-- both there is no row to lock and so none is returned, which the caller must treat as an error.
SELECT 1 FROM order_numbering o, exhibition_order_numbering e FOR UPDATE OF o, e;

-- name: OrderPrefixUsed :one
-- Served by orders_number_prefix_idx, as the next one is by its own index.
SELECT EXISTS (SELECT 1 FROM orders WHERE rtrim(number, '0123456789') = sqlc.arg('prefix')::text);

-- name: ExhibitionOrderPrefixUsed :one
SELECT EXISTS (SELECT 1 FROM exhibition_orders WHERE rtrim(number, '0123456789') = sqlc.arg('prefix')::text);
