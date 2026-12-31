-- name: NextBillingSeq :one
-- Runs inside the creating transaction: the row lock keeps numbers gap-free.
UPDATE billing_numbering SET next_seq = next_seq + 1 WHERE kind = $1 RETURNING next_seq;

-- name: InsertBillingDoc :one
INSERT INTO billing_docs (kind, seq, number, doc_date, customer_id, party_name, party_mobile, notes, created_by, client_ref)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id;

-- name: GetBillingDocByClientRef :one
SELECT id, kind FROM billing_docs WHERE client_ref = $1;

-- name: UpdateBillingDoc :exec
UPDATE billing_docs SET doc_date = $2, customer_id = $3, party_name = $4, party_mobile = $5, notes = $6 WHERE id = $1;

-- name: SetBillingDocStatus :exec
UPDATE billing_docs SET status = $2 WHERE id = $1;

-- name: GetBillingDocForUpdate :one
SELECT * FROM billing_docs WHERE id = $1 FOR UPDATE;

-- name: GetBillingDoc :one
SELECT d.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name
FROM billing_docs d LEFT JOIN users u ON u.id = d.created_by
WHERE d.id = $1;

-- name: ListBillingDocs :many
-- Empty kind, status and q match everything. q is already escaped for LIKE with '!'.
SELECT d.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name, count(*) OVER () AS total_count
FROM billing_docs d LEFT JOIN users u ON u.id = d.created_by
WHERE (sqlc.arg('kind')::text = '' OR d.kind = sqlc.arg('kind')::text)
  AND (sqlc.arg('status')::text = '' OR d.status = sqlc.arg('status')::text)
  AND (sqlc.arg('q')::text = '' OR d.number ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!'
       OR d.party_name ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!'
       OR d.party_mobile ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!'
       OR d.notes ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!')
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: ListBillingLines :many
SELECT * FROM billing_lines WHERE doc_id = ANY(sqlc.arg('doc_ids')::bigint[]) ORDER BY doc_id, position;

-- name: InsertBillingLine :exec
INSERT INTO billing_lines (doc_id, kind, position, design_id, design_code, item_name, category_id, category_name, pieces,
    purity, metal, gross_weight_g, net_weight_g, touch, wastage_pct, labour_type, labour_value, fine_g, labour_rs)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: DeleteBillingLines :exec
DELETE FROM billing_lines WHERE doc_id = $1;

-- name: FindBillingDesign :one
-- By code or an earlier number. Capitals do not count, deleted designs are not offered.
SELECT d.id, d.code, d.name, d.category_id, c.name AS category_name, COALESCE(m.code, '')::text AS locked_alloy
FROM master_designs d
JOIN categories c ON c.id = d.category_id
LEFT JOIN metals m ON m.id = d.locked_metal_id
WHERE d.deleted_at IS NULL
  AND (lower(d.code) = lower($1) OR d.id IN (SELECT design_id FROM design_code_history WHERE lower(old_code) = lower($1)))
ORDER BY lower(d.code) = lower($1) DESC LIMIT 1;

-- name: GetBillingCategoryName :one
SELECT name FROM categories WHERE id = $1;

-- name: SearchBillingItems :many
-- Codes that start with q come first. q is already escaped for LIKE with '!'. earlier_code is the design's
-- earlier number when q is exactly that (an old printed tag).
SELECT d.code, d.name, d.category_id, COALESCE(m.code, '')::text AS locked_alloy, COALESCE(h.old_code, '')::text AS earlier_code
FROM master_designs d
LEFT JOIN metals m ON m.id = d.locked_metal_id
LEFT JOIN LATERAL (
    SELECT id, old_code FROM design_code_history
    WHERE design_id = d.id AND old_code ILIKE sqlc.arg('q')::text ESCAPE '!' ORDER BY id DESC LIMIT 1
) h ON true
WHERE d.deleted_at IS NULL
  AND (d.code ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!' OR d.name ILIKE '%' || sqlc.arg('q')::text || '%' ESCAPE '!'
       OR h.id IS NOT NULL)
ORDER BY (h.id IS NOT NULL) DESC, (d.code ILIKE sqlc.arg('q')::text || '%' ESCAPE '!') DESC, d.code
LIMIT 10;

-- name: BillingStock :many
-- What is left of each item: opening stock + purchases - bills, active documents only. An item is a design
-- (by id, so a changed number stays one item) or a typed name, apart per metal and purity; capitals do not
-- count. Fine = net x (touch + wastage) / 100 (owner, Dec 31 2026); labour is not in it.
SELECT COALESCE(d.code, '')::text AS design_code,
       (CASE WHEN l.design_id IS NULL THEN min(l.item_name) ELSE COALESCE(NULLIF(d.name, ''), d.code) END)::text AS item_name,
       l.metal, (min(l.purity COLLATE "C"))::text AS purity,
       COALESCE(sum(s.sign * l.pieces), 0)::bigint AS pieces,
       (count(*) FILTER (WHERE l.pieces IS NULL))::int AS lines_without_pieces,
       COALESCE(sum(s.sign * l.gross_weight_g), 0)::numeric AS gross_weight_g,
       COALESCE(sum(s.sign * l.net_weight_g), 0)::numeric AS net_weight_g,
       COALESCE(sum(s.sign * round(l.net_weight_g * (l.touch + l.wastage_pct) / 100, 3)), 0)::numeric AS fine_g
FROM billing_lines l
JOIN billing_docs b ON b.id = l.doc_id AND b.status = 'active'
CROSS JOIN LATERAL (SELECT CASE WHEN l.kind = 'sale' THEN -1 ELSE 1 END AS sign) s
LEFT JOIN master_designs d ON d.id = l.design_id
GROUP BY l.design_id, d.code, d.name, CASE WHEN l.design_id IS NULL THEN lower(l.item_name) END, l.metal, lower(l.purity)
ORDER BY l.design_id IS NULL, d.code, lower(min(l.item_name)), l.metal, lower(l.purity);
