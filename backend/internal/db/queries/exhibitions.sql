-- name: CreateExhibition :one
INSERT INTO exhibitions (name, place, starts_on, ends_on, announcement_link, visitor_token, form_open, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: UpdateExhibition :one
UPDATE exhibitions SET name = $2, place = $3, starts_on = $4, ends_on = $5, announcement_link = $6, form_open = $7
WHERE id = $1 RETURNING *;

-- name: SetExhibitionToken :one
UPDATE exhibitions SET visitor_token = $2 WHERE id = $1 RETURNING *;

-- name: GetExhibition :one
SELECT * FROM exhibitions WHERE id = $1;

-- name: GetExhibitionByToken :one
SELECT * FROM exhibitions WHERE visitor_token = $1;

-- name: ListExhibitions :many
SELECT e.*,
       (SELECT count(*) FROM exhibition_visits v WHERE v.exhibition_id = e.id)::int AS visitors,
       (SELECT count(*) FROM exhibition_orders o WHERE o.exhibition_id = e.id AND o.status <> 'dropped')::int AS orders
FROM exhibitions e
ORDER BY e.starts_on DESC, e.id DESC;

-- name: GetCustomerByPhone :one
SELECT * FROM customers WHERE country_code = @country_code AND mobile = @mobile;

-- name: GetCustomer :one
SELECT * FROM customers WHERE id = $1;

-- name: CreateCustomer :one
INSERT INTO customers (name, country_code, mobile, city, shop_name, customer_type, gst_number, whatsapp_consent, consent_at,
                       first_exhibition_id, source, created_by)
VALUES (@name, @country_code, @mobile, @city, @shop_name, @customer_type, @gst_number, @whatsapp_consent::boolean,
        CASE WHEN @whatsapp_consent::boolean THEN now() END, @first_exhibition_id, @source, @created_by)
RETURNING *;

-- name: UpdateCustomer :one
-- consent_at moves only when consent is given anew; withdrawing clears it.
UPDATE customers SET name = @name, city = @city, shop_name = @shop_name, customer_type = @customer_type,
    gst_number = @gst_number,
    consent_at = CASE WHEN NOT @whatsapp_consent::boolean THEN NULL
                      WHEN whatsapp_consent THEN consent_at ELSE now() END,
    whatsapp_consent = @whatsapp_consent::boolean
WHERE id = @id RETURNING *;

-- name: GiveCustomerConsent :exec
-- A visitor who ticks consent on the form gives it; the form never takes consent away.
UPDATE customers SET whatsapp_consent = true, consent_at = now() WHERE id = $1 AND NOT whatsapp_consent;

-- name: ListCustomers :many
-- q matches name, mobile, city or shop name; exhibition_id (0 = all) keeps visitors of one exhibition.
SELECT c.*, count(*) OVER ()::int AS total
FROM customers c
WHERE (sqlc.arg(q)::text = '' OR c.name ILIKE '%' || sqlc.arg(q) || '%' OR (c.country_code || c.mobile) LIKE '%' || sqlc.arg(q) || '%'
       OR c.city ILIKE '%' || sqlc.arg(q) || '%' OR c.shop_name ILIKE '%' || sqlc.arg(q) || '%')
  AND (sqlc.arg(exhibition_id)::bigint = 0 OR EXISTS (
        SELECT 1 FROM exhibition_visits v WHERE v.customer_id = c.id AND v.exhibition_id = sqlc.arg(exhibition_id)::bigint))
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: UpsertVisit :one
INSERT INTO exhibition_visits (exhibition_id, customer_id, source) VALUES ($1, $2, $3)
ON CONFLICT (exhibition_id, customer_id) DO UPDATE SET last_seen_at = now()
RETURNING *;

-- name: SetVisitInterest :one
INSERT INTO exhibition_visits (exhibition_id, customer_id, interest, source) VALUES ($1, $2, $3, 'staff')
ON CONFLICT (exhibition_id, customer_id) DO UPDATE SET interest = EXCLUDED.interest, last_seen_at = now()
RETURNING *;

-- name: ListCustomerVisits :many
SELECT v.*, e.name AS exhibition_name FROM exhibition_visits v JOIN exhibitions e ON e.id = v.exhibition_id
WHERE v.customer_id = $1 ORDER BY v.first_seen_at DESC;

-- name: ListExhibitionVisitors :many
SELECT v.id AS visit_id, v.interest, v.source AS visit_source, v.first_seen_at, v.last_seen_at,
       c.id, c.name, c.country_code, c.mobile, c.city, c.shop_name, c.customer_type, c.whatsapp_consent,
       (SELECT count(*) FROM exhibition_orders o
         WHERE o.customer_id = c.id AND o.exhibition_id = v.exhibition_id AND o.status <> 'dropped')::int AS orders
FROM exhibition_visits v JOIN customers c ON c.id = v.customer_id
WHERE v.exhibition_id = $1
ORDER BY v.first_seen_at DESC, v.id DESC;

-- name: AddCustomerRemark :one
INSERT INTO customer_remarks (customer_id, exhibition_id, body, created_by) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListCustomerRemarks :many
SELECT r.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name, COALESCE(e.name, '')::text AS exhibition_name
FROM customer_remarks r
LEFT JOIN users u ON u.id = r.created_by
LEFT JOIN exhibitions e ON e.id = r.exhibition_id
WHERE r.customer_id = $1 ORDER BY r.id DESC;

-- name: NextExhibitionOrderSeq :one
UPDATE exhibition_order_numbering SET next_seq = next_seq + 1 WHERE id RETURNING next_seq;

-- name: CreateExhibitionOrder :one
INSERT INTO exhibition_orders (seq, number, exhibition_id, customer_id, notes, created_by)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateExhibitionOrder :one
UPDATE exhibition_orders SET notes = $2, status = $3 WHERE id = $1 RETURNING *;

-- name: GetExhibitionOrder :one
SELECT * FROM exhibition_orders WHERE id = $1;

-- name: MarkExhibitionOrderSent :exec
UPDATE exhibition_orders SET whatsapp_sent_at = now() WHERE id = $1;

-- name: DeleteExhibitionOrderLines :exec
DELETE FROM exhibition_order_lines WHERE order_id = $1;

-- name: AddExhibitionOrderLine :exec
INSERT INTO exhibition_order_lines (order_id, position, design_id, design_code, design_name, pieces, purity, size)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListExhibitionOrderLines :many
SELECT * FROM exhibition_order_lines WHERE order_id = $1 ORDER BY position;

-- name: ListExhibitionOrders :many
-- day (optional) keeps the orders created that day in the given time zone.
SELECT o.*, c.name AS customer_name, c.country_code AS customer_country_code, c.mobile AS customer_mobile, c.city AS customer_city,
       c.whatsapp_consent AS customer_consent,
       COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name,
       (SELECT COALESCE(sum(l.pieces), 0) FROM exhibition_order_lines l WHERE l.order_id = o.id)::int AS pieces,
       (SELECT count(*) FROM exhibition_order_lines l WHERE l.order_id = o.id)::int AS line_count
FROM exhibition_orders o
JOIN customers c ON c.id = o.customer_id
LEFT JOIN users u ON u.id = o.created_by
WHERE o.exhibition_id = sqlc.arg(exhibition_id)::bigint
  AND (sqlc.narg(day)::date IS NULL OR (o.created_at AT TIME ZONE sqlc.arg(tz)::text)::date = sqlc.narg(day)::date)
  AND (sqlc.narg(customer_id)::bigint IS NULL OR o.customer_id = sqlc.narg(customer_id)::bigint)
ORDER BY o.seq;

-- name: ListCustomerExhibitionOrders :many
SELECT o.*, e.name AS exhibition_name FROM exhibition_orders o JOIN exhibitions e ON e.id = o.exhibition_id
WHERE o.customer_id = $1 ORDER BY o.seq DESC;

-- name: FindDesignForOrder :one
-- A typed or scanned code: capitals do not count, deleted designs are not offered.
SELECT id, code, name, size FROM master_designs WHERE lower(code) = lower($1) AND deleted_at IS NULL;

-- name: LogWhatsappMessage :one
INSERT INTO whatsapp_messages (customer_id, exhibition_order_id, kind, to_number, body, status, error, sent_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: ListOrderWhatsappMessages :many
SELECT m.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS sent_by_name
FROM whatsapp_messages m LEFT JOIN users u ON u.id = m.sent_by
WHERE m.exhibition_order_id = $1 ORDER BY m.id DESC;

-- name: ListCustomerWhatsappMessages :many
SELECT m.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS sent_by_name
FROM whatsapp_messages m LEFT JOIN users u ON u.id = m.sent_by
WHERE m.customer_id = $1 ORDER BY m.id DESC LIMIT 100;

-- name: ListDesignsForTags :many
-- Designs for item tags, in code order: by id, by code (capitals do not count) or a whole category.
SELECT id, code, name, size FROM master_designs
WHERE deleted_at IS NULL
  AND (id = ANY(sqlc.arg(ids)::bigint[])
       OR lower(code) = ANY(SELECT lower(c) FROM unnest(sqlc.arg(codes)::text[]) AS c)
       OR (sqlc.arg(category_id)::bigint > 0 AND category_id = sqlc.arg(category_id)::bigint))
ORDER BY code;

-- name: ListTagWeights :many
-- Gross weight (metal plus baseline stones) per active metal of each design's first live variation,
-- heaviest alloy first (22K before 18K), for weight tags and the stall's design lookup. NULL gross
-- means stone data is missing.
SELECT v.design_id, v.code AS variation_code, m.code AS metal_code, w.gross_weight_g
FROM cad_variations v
JOIN variation_metal_weights w ON w.variation_id = v.id
JOIN metals m ON m.id = w.metal_id AND m.active
WHERE v.design_id = ANY(sqlc.arg(design_ids)::bigint[]) AND v.deleted_at IS NULL
  AND v.seq = (SELECT min(x.seq) FROM cad_variations x WHERE x.design_id = v.design_id AND x.deleted_at IS NULL)
ORDER BY v.design_id, m.specific_gravity DESC, m.code;

-- name: ListSettings :many
SELECT * FROM app_settings ORDER BY key;

-- name: UpsertSetting :exec
INSERT INTO app_settings (key, value, updated_by) VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: DeleteSetting :exec
DELETE FROM app_settings WHERE key = $1;

-- name: ListStallDesigns :many
-- What stall staff may see of the catalog: code, name and size (no CAD files, costing or stone data).
SELECT id, code, name, size FROM master_designs
WHERE deleted_at IS NULL
  AND (sqlc.arg(q)::text = '' OR code ILIKE '%' || sqlc.arg(q) || '%' OR name ILIKE '%' || sqlc.arg(q) || '%')
ORDER BY (lower(code) = lower(sqlc.arg(q)::text)) DESC, code
LIMIT sqlc.arg(lim);

-- name: UseOTPProof :execrows
-- A checked WhatsApp code's proof is spent once, within max_age of the check, for that number only.
UPDATE otp_challenges SET proof_used_at = now()
WHERE proof_hash = @proof_hash AND country_code = @country_code AND mobile = @mobile AND purpose = @purpose
  AND proof_used_at IS NULL AND verified_at > now() - sqlc.arg(max_age)::interval;

-- name: MarkCustomerVerified :exec
UPDATE customers SET whatsapp_verified_at = now() WHERE id = $1;

-- name: UpdateCustomerFromVisitor :one
-- A visitor who proved their number with a WhatsApp code may correct their own details.
UPDATE customers SET name = @name, city = @city, shop_name = @shop_name,
    customer_type = CASE WHEN @customer_type::text = '' THEN customer_type ELSE @customer_type::text END,
    whatsapp_verified_at = now()
WHERE id = @id RETURNING *;
