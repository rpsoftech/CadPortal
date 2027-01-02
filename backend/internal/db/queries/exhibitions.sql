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
  AND (sqlc.arg(checked)::text = ''
       OR (sqlc.arg(checked)::text = 'yes' AND c.whatsapp_verified_at IS NOT NULL)
       OR (sqlc.arg(checked)::text = 'no' AND c.whatsapp_verified_at IS NULL))
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: UpsertVisit :one
INSERT INTO exhibition_visits (exhibition_id, customer_id, source) VALUES ($1, $2, $3)
ON CONFLICT (exhibition_id, customer_id) DO UPDATE SET last_seen_at = now()
RETURNING *;

-- name: VisitExists :one
SELECT EXISTS (SELECT 1 FROM exhibition_visits WHERE exhibition_id = $1 AND customer_id = $2)::boolean;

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
       (c.card_photo_key <> '')::boolean AS has_card_photo,
       -- Name, shop or city still to fill (a WhatsApp chat stopped halfway): staff fill it from the card.
       (c.name = 'Visitor' OR c.shop_name = '' OR c.city = '')::boolean AS details_missing,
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
INSERT INTO exhibition_orders (seq, number, exhibition_id, customer_id, notes, created_by, client_ref)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg(client_ref)) RETURNING *;

-- name: ExhibitionOrderByClientRef :one
SELECT id, exhibition_id, customer_id FROM exhibition_orders WHERE client_ref = $1;

-- name: ListStallDesignCodes :many
-- Every design a stall phone keeps for orders without internet: code, name, size and alloy lock only.
SELECT d.code, d.name, d.size, COALESCE(m.code, '')::text AS locked_alloy FROM master_designs d
LEFT JOIN metals m ON m.id = d.locked_metal_id
WHERE d.deleted_at IS NULL ORDER BY d.code LIMIT 20000;

-- name: UpdateExhibitionOrder :one
UPDATE exhibition_orders SET notes = $2, status = $3 WHERE id = $1 RETURNING *;

-- name: GetExhibitionOrder :one
SELECT * FROM exhibition_orders WHERE id = $1;

-- name: MarkExhibitionOrderSent :exec
UPDATE exhibition_orders SET whatsapp_sent_at = now() WHERE id = $1;

-- name: DeleteExhibitionOrderLines :exec
DELETE FROM exhibition_order_lines WHERE order_id = $1;

-- name: AddExhibitionOrderLine :exec
INSERT INTO exhibition_order_lines (order_id, position, design_id, design_code, design_name, pieces, purity, size, photo_key, notes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg(photo_key), $9);

-- name: ListExhibitionOrderLines :many
SELECT * FROM exhibition_order_lines WHERE order_id = $1 ORDER BY position;

-- name: ListExhibitionOrders :many
-- day (optional) keeps the orders created that day in the given time zone.
SELECT o.*, c.name AS customer_name, c.country_code AS customer_country_code, c.mobile AS customer_mobile, c.city AS customer_city,
       c.whatsapp_consent AS customer_consent,
       COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name,
       (SELECT COALESCE(sum(l.pieces), 0) FROM exhibition_order_lines l WHERE l.order_id = o.id)::int AS pieces,
       (SELECT count(*) FROM exhibition_order_lines l WHERE l.order_id = o.id)::int AS line_count,
       (SELECT count(*) FROM exhibition_order_lines l WHERE l.order_id = o.id AND l.design_code = '')::int AS needs_design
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
SELECT d.id, d.code, d.name, d.size, COALESCE(m.code, '')::text AS locked_alloy
FROM master_designs d LEFT JOIN metals m ON m.id = d.locked_metal_id
WHERE d.deleted_at IS NULL
  AND (lower(d.code) = lower($1) OR d.id = (SELECT design_id FROM design_code_history WHERE lower(old_code) = lower($1)))
ORDER BY lower(d.code) = lower($1) DESC LIMIT 1;

-- name: LogWhatsappMessage :one
INSERT INTO whatsapp_messages (customer_id, exhibition_order_id, kind, to_number, body, status, error, sent_by, wa_message_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: ListOrderWhatsappMessages :many
SELECT m.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS sent_by_name
FROM whatsapp_messages m LEFT JOIN users u ON u.id = m.sent_by
WHERE m.exhibition_order_id = $1 ORDER BY m.id DESC;

-- name: ListCustomerWhatsappMessages :many
SELECT m.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS sent_by_name
FROM whatsapp_messages m LEFT JOIN users u ON u.id = m.sent_by
WHERE m.customer_id = $1 ORDER BY m.id DESC LIMIT 100;

-- name: ListDesignsForTags :many
-- Designs for item tags, in code order: by id, by code or an earlier number (capitals do not count) or
-- a whole category. old_codes are the design's earlier numbers, in small letters.
SELECT id, code, name, size,
    COALESCE((SELECT array_agg(lower(h.old_code)) FROM design_code_history h WHERE h.design_id = master_designs.id), '{}')::text[] AS old_codes
FROM master_designs
WHERE deleted_at IS NULL
  AND (id = ANY(sqlc.arg(ids)::bigint[])
       OR lower(code) = ANY(SELECT lower(c) FROM unnest(sqlc.arg(codes)::text[]) AS c)
       OR id IN (SELECT design_id FROM design_code_history WHERE lower(old_code) = ANY(SELECT lower(c) FROM unnest(sqlc.arg(codes)::text[]) AS c))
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
SELECT d.id, d.code, d.name, d.size, COALESCE(m.code, '')::text AS locked_alloy FROM master_designs d
LEFT JOIN metals m ON m.id = d.locked_metal_id
WHERE d.deleted_at IS NULL
  AND (sqlc.arg(q)::text = '' OR d.code ILIKE '%' || sqlc.arg(q) || '%' OR d.name ILIKE '%' || sqlc.arg(q) || '%'
       OR d.id IN (SELECT h.design_id FROM design_code_history h WHERE lower(h.old_code) = lower(sqlc.arg(q)::text)))
ORDER BY (lower(d.code) = lower(sqlc.arg(q)::text)) DESC, d.code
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

-- name: UpdateExhibitionMessages :one
UPDATE exhibitions SET otp_template = @otp_template, welcome_template = @welcome_template,
    contact_name = @contact_name, contact_numbers = @contact_numbers,
    contact_card = COALESCE(sqlc.narg(contact_card)::boolean, contact_card)
WHERE id = @id RETURNING *;

-- name: QueueWhatsapp :one
INSERT INTO whatsapp_outbox (customer_id, exhibition_id, kind, to_numbers, body, file_name, file_data, created_by)
VALUES (@customer_id, @exhibition_id, @kind, @to_numbers::text[], @body, @file_name, @file_data, @created_by)
RETURNING id;

-- name: QueueBotMessage :one
-- A message of the chat bot module: text, or pictures by their addresses with a caption.
INSERT INTO whatsapp_outbox (customer_id, exhibition_id, kind, to_numbers, body, bot_ref, media_urls)
VALUES (@customer_id, @exhibition_id, 'chat', ARRAY[@to_number::text], @body, @bot_ref, @media_urls::text[])
RETURNING id;

-- name: PortalSentTo :one
-- The portal (not the bot) queued or sent a message to this number since the given time. An order slip
-- goes at once, so it is only in the log; a code is no answer to what the person wrote.
SELECT (EXISTS (SELECT 1 FROM whatsapp_outbox o WHERE o.kind <> 'chat' AND @number::text = ANY (o.to_numbers)
                AND o.created_at > @since AND o.status IN ('queued', 'sent'))
     OR EXISTS (SELECT 1 FROM whatsapp_messages m WHERE m.kind NOT IN ('chat', 'otp') AND m.to_number = @number::text
                AND m.created_at > @since AND m.status = 'sent'))::boolean;

-- name: PortalOwnMessage :one
-- A message the WhatsApp server reports as sent from the stall number is the portal's own: by its id,
-- or the same text queued or sent to that number in the last 15 minutes. A code's text is logged masked.
-- A picture without a caption matches only while one is going out: once sent, its id is saved with it.
SELECT (EXISTS (SELECT 1 FROM whatsapp_messages WHERE wa_message_id = @wa_message_id::text AND wa_message_id <> '')
     OR EXISTS (SELECT 1 FROM whatsapp_outbox WHERE @number::text = ANY (to_numbers)
                AND btrim(body) = btrim(@body::text) AND created_at > now() - interval '15 minutes'
                AND CASE WHEN btrim(body) <> '' THEN status IN ('queued', 'sent')
                         ELSE status = 'queued' AND (file_name <> '' OR cardinality(media_urls) > 0) END)
     OR EXISTS (SELECT 1 FROM whatsapp_messages WHERE to_number = @number::text AND created_at > now() - interval '15 minutes'
                AND btrim(body) <> '' AND (btrim(body) = btrim(@body::text)
                     OR (kind = 'otp' AND btrim(@body::text) LIKE
                         replace(replace(replace(replace(btrim(body), '\', '\\'), '%', '\%'), '_', '\_'), '••••••', '______')))))::boolean;

-- name: ListCustomerOutbox :many
SELECT id, kind, to_numbers, body, file_name, status, results, error, created_at, sent_at
FROM whatsapp_outbox WHERE customer_id = $1 ORDER BY id DESC LIMIT 50;

-- name: SetCustomerOptOut :one
UPDATE customers SET whatsapp_opt_out = @opt_out::boolean WHERE id = @id RETURNING *;

-- name: WelcomeQueued :one
-- A welcome that failed (the WhatsApp server was wrong or down) does not count, so the next visit sends it.
-- Counted for the number it went to: a shop's other number that wrote has its own welcome.
SELECT EXISTS (SELECT 1 FROM whatsapp_outbox WHERE customer_id = @customer_id AND exhibition_id = @exhibition_id AND kind = 'greeting'
               AND status <> 'failed' AND @number::text = ANY (to_numbers))::boolean;

-- name: ListCustomerContacts :many
SELECT k.*, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS staff_checked_by_name
FROM customer_contacts k LEFT JOIN users u ON u.id = k.staff_checked_by
WHERE k.customer_id = $1 ORDER BY k.id;

-- name: GetContactByPhone :one
SELECT k.*, c.name AS customer_name, c.shop_name AS customer_shop
FROM customer_contacts k JOIN customers c ON c.id = k.customer_id
WHERE k.country_code = @country_code AND k.mobile = @mobile;

-- name: AddCustomerContact :one
INSERT INTO customer_contacts (customer_id, name, role, country_code, mobile, created_by)
VALUES (@customer_id, @name, @role, @country_code, @mobile, @created_by) RETURNING *;

-- name: MoveCustomerContact :one
UPDATE customer_contacts SET customer_id = @customer_id, name = @name, role = @role
WHERE id = @id RETURNING *;

-- name: UpdateCustomerContact :one
UPDATE customer_contacts SET name = @name, role = @role, opted_out = @opted_out::boolean,
    staff_checked_by = CASE WHEN NOT @staff_checked::boolean THEN NULL
                            WHEN staff_checked_at IS NOT NULL THEN staff_checked_by ELSE @checked_by END,
    staff_checked_at = CASE WHEN NOT @staff_checked::boolean THEN NULL
                            WHEN staff_checked_at IS NOT NULL THEN staff_checked_at ELSE now() END
WHERE id = @id AND customer_id = @customer_id RETURNING *;

-- name: SetContactOptOut :exec
UPDATE customer_contacts SET opted_out = @opt_out::boolean WHERE id = @id;

-- name: SetContactName :exec
UPDATE customer_contacts SET name = @name WHERE id = @id;

-- name: SplitSavedNumber :one
-- The country code and mobile of a full number as staff saved it, for codes the portal cannot split itself.
SELECT country_code, mobile FROM customers WHERE country_code || mobile = @number::text
UNION ALL
SELECT country_code, mobile FROM customer_contacts WHERE country_code || mobile = @number::text
LIMIT 1;

-- name: DeleteCustomerContact :execrows
DELETE FROM customer_contacts WHERE id = @id AND customer_id = @customer_id;

-- name: SetCustomerStaffCheck :one
UPDATE customers SET
    staff_checked_by = CASE WHEN NOT @staff_checked::boolean THEN NULL
                            WHEN staff_checked_at IS NOT NULL THEN staff_checked_by ELSE @checked_by END,
    staff_checked_at = CASE WHEN NOT @staff_checked::boolean THEN NULL
                            WHEN staff_checked_at IS NOT NULL THEN staff_checked_at ELSE now() END
WHERE id = @id RETURNING *;

-- name: SetCustomerCardPhoto :one
UPDATE customers SET card_photo_key = @card_photo_key, card_photo_type = @card_photo_type WHERE id = @id RETURNING *;

-- name: LatestCustomerExhibition :one
SELECT e.* FROM exhibition_visits v JOIN exhibitions e ON e.id = v.exhibition_id
WHERE v.customer_id = $1 ORDER BY v.last_seen_at DESC LIMIT 1;

-- name: RecordCustomerWhatsappResult :exec
-- The WhatsApp server's answer for a number, on the customer whose own number it is.
UPDATE customers SET whatsapp_status = @status, whatsapp_checked_at = now()
WHERE country_code || mobile = @number::text;

-- name: RecordContactWhatsappResult :exec
UPDATE customer_contacts SET whatsapp_status = @status, whatsapp_checked_at = now()
WHERE country_code || mobile = @number::text;

-- name: UpdateCustomerFromImport :one
-- A sheet row for a number already in the list fills in what it has; empty cells keep what is saved.
UPDATE customers SET
    name = CASE WHEN @name::text = '' THEN name ELSE @name::text END,
    city = CASE WHEN @city::text = '' THEN city ELSE @city::text END,
    shop_name = CASE WHEN @shop_name::text = '' THEN shop_name ELSE @shop_name::text END,
    customer_type = CASE WHEN @customer_type::text = '' THEN customer_type ELSE @customer_type::text END,
    gst_number = CASE WHEN @gst_number::text = '' THEN gst_number ELSE @gst_number::text END
WHERE id = @id RETURNING *;

-- name: TopExhibitionDesigns :many
-- The day-end summary: designs ranked by pieces asked for, with how many orders asked for them.
SELECT l.design_code, COALESCE(d.name, '')::text AS design_name,
       count(DISTINCT o.id)::int AS orders, sum(l.pieces)::int AS pieces
FROM exhibition_order_lines l
JOIN exhibition_orders o ON o.id = l.order_id
LEFT JOIN master_designs d ON d.id = l.design_id
WHERE o.exhibition_id = sqlc.arg(exhibition_id) AND o.status <> 'dropped'
  AND (sqlc.narg(day)::date IS NULL OR (o.created_at AT TIME ZONE sqlc.arg(tz)::text)::date = sqlc.narg(day)::date)
GROUP BY l.design_code, d.name
ORDER BY pieces DESC, orders DESC, l.design_code
LIMIT 50;

-- name: AddLikedDesign :exec
INSERT INTO customer_liked_designs (customer_id, design_id, exhibition_id, created_by)
VALUES (@customer_id, @design_id, @exhibition_id, @created_by) ON CONFLICT DO NOTHING;

-- name: RemoveLikedDesign :execrows
DELETE FROM customer_liked_designs WHERE customer_id = @customer_id AND design_id = @design_id;

-- name: ListLikedDesigns :many
SELECT l.design_id, d.code, d.name, d.size, l.exhibition_id, l.created_at
FROM customer_liked_designs l JOIN master_designs d ON d.id = l.design_id
WHERE l.customer_id = $1 ORDER BY l.created_at;

-- name: ExhibitionBroadcastNumbers :many
-- Visitors of an exhibition who agreed to WhatsApp updates and did not opt out, and whose number is
-- known to be on WhatsApp: checked with a code, or a message to it went through.
SELECT DISTINCT c.id, (c.country_code || c.mobile)::text AS number
FROM exhibition_visits v JOIN customers c ON c.id = v.customer_id
WHERE v.exhibition_id = $1 AND c.whatsapp_consent AND NOT c.whatsapp_opt_out
  AND (c.whatsapp_verified_at IS NOT NULL OR c.whatsapp_status = 'on_whatsapp')
ORDER BY c.id;

-- name: OptedOutNumbers :many
-- Of these numbers, the ones whose customer or contact asked for no messages.
SELECT (country_code || mobile)::text AS number FROM customers
WHERE whatsapp_opt_out AND (country_code || mobile) = ANY(@numbers::text[])
UNION
SELECT (country_code || mobile)::text FROM customer_contacts
WHERE opted_out AND (country_code || mobile) = ANY(@numbers::text[]);

-- name: ListWhatsappLog :many
-- Every WhatsApp send, newest first, for the admin's log screen: codes included, failures with
-- the WhatsApp server's own reason.
SELECT m.id, m.kind, m.to_number, m.body, m.status, m.error, m.created_at,
       m.customer_id, COALESCE(c.name, '')::text AS customer_name,
       COALESCE(NULLIF(u.name, ''), u.email, '')::text AS sent_by_name
FROM whatsapp_messages m
LEFT JOIN customers c ON c.id = m.customer_id
LEFT JOIN users u ON u.id = m.sent_by
WHERE (NOT sqlc.arg(failed_only)::bool OR m.status = 'failed')
  AND (sqlc.arg(kind)::text = '' OR m.kind = sqlc.arg(kind)::text)
ORDER BY m.id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: SetExhibitionContactVcf :one
-- An exhibition's own contact card file; an empty name and nil data take it off.
UPDATE exhibitions SET contact_vcf = @contact_vcf, contact_vcf_name = @contact_vcf_name WHERE id = @id RETURNING *;

-- name: BulkRecipients :many
-- Who a message to many people may go to: agreed to WhatsApp updates, did not opt out, and the number
-- is known to be on WhatsApp (checked with a code, or an earlier message went through). With an
-- exhibition, only its visitors; with customer ids, only those.
SELECT c.id, c.name, c.shop_name, c.country_code, c.mobile
FROM customers c
WHERE c.whatsapp_consent AND NOT c.whatsapp_opt_out
  AND (c.whatsapp_verified_at IS NOT NULL OR c.whatsapp_status = 'on_whatsapp')
  AND (sqlc.arg(exhibition_id)::bigint = 0 OR EXISTS (
        SELECT 1 FROM exhibition_visits v WHERE v.customer_id = c.id AND v.exhibition_id = sqlc.arg(exhibition_id)::bigint))
  AND (cardinality(sqlc.arg(customer_ids)::bigint[]) = 0 OR c.id = ANY(sqlc.arg(customer_ids)::bigint[]))
ORDER BY c.id;

-- name: QueueBulk :exec
INSERT INTO whatsapp_outbox (customer_id, exhibition_id, kind, to_numbers, body, batch, created_by)
VALUES (@customer_id, @exhibition_id, 'bulk', @to_numbers, @body, @batch, @created_by);

-- name: ListBulkBatches :many
SELECT batch, min(created_at)::timestamptz AS created_at, min(body)::text AS sample,
       count(*)::int AS total,
       count(*) FILTER (WHERE status = 'queued')::int AS queued,
       count(*) FILTER (WHERE status = 'sent')::int AS sent,
       count(*) FILTER (WHERE status = 'failed')::int AS failed,
       count(*) FILTER (WHERE status = 'skipped')::int AS skipped
FROM whatsapp_outbox WHERE kind = 'bulk' AND batch <> ''
GROUP BY batch ORDER BY min(id) DESC LIMIT 30;

-- name: CancelBulkBatch :execrows
UPDATE whatsapp_outbox SET status = 'skipped', error = 'cancelled' WHERE batch = @batch AND status = 'queued';

-- name: LastWelcome :one
-- The newest welcome for a customer at an exhibition, if any.
SELECT id, status, created_at, sent_at FROM whatsapp_outbox
WHERE customer_id = $1 AND exhibition_id = $2 AND kind = 'greeting' ORDER BY id DESC LIMIT 1;

-- name: SetDesignAlloyLock :execrows
UPDATE master_designs SET locked_metal_id = sqlc.narg(metal_id), updated_at = now() WHERE id = @id AND deleted_at IS NULL;

-- name: ListDesignLocks :many
SELECT d.id, m.code FROM master_designs d JOIN metals m ON m.id = d.locked_metal_id WHERE d.id = ANY(@ids::bigint[]);

-- name: ChangeCustomerPhone :one
-- A corrected number has not been proven: it loses the WhatsApp check, the reachability seen on the old
-- number and the staff check against the visiting card, until they are done again for the new one.
UPDATE customers SET country_code = @country_code, mobile = @mobile,
    whatsapp_verified_at = NULL, whatsapp_status = 'unknown', staff_checked_by = NULL, staff_checked_at = NULL
WHERE id = @id RETURNING *;

-- name: SkipQueuedForNumber :exec
-- Messages still waiting for a customer's old number are not sent to it once the number is corrected.
UPDATE whatsapp_outbox SET status = 'skipped', error = 'the customer''s number was changed before it was sent'
WHERE customer_id = @customer_id AND status = 'queued' AND @old_number::text = ANY (to_numbers);

-- name: ExhibitionDayStats :one
-- The reception dashboard's counts for one day (in the given time zone), or every day when day is null.
-- A visitor counts on the day they were first marked at this exhibition; "new" means their customer record
-- was made that same day, the rest were already in the list (an earlier exhibition, the sheet import).
SELECT
  (SELECT count(*) FROM exhibition_visits v
    WHERE v.exhibition_id = @exhibition_id::bigint
      AND (sqlc.narg(day)::date IS NULL OR (v.first_seen_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date))::int AS visitors,
  (SELECT count(*) FROM exhibition_visits v JOIN customers c ON c.id = v.customer_id
    WHERE v.exhibition_id = @exhibition_id::bigint
      AND (sqlc.narg(day)::date IS NULL OR (v.first_seen_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date)
      AND (c.created_at AT TIME ZONE @tz::text)::date = (v.first_seen_at AT TIME ZONE @tz::text)::date)::int AS new_visitors,
  (SELECT count(*) FROM exhibition_visits v
    WHERE v.exhibition_id = @exhibition_id::bigint AND v.interest = 'interested'
      AND (sqlc.narg(day)::date IS NULL OR (v.first_seen_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date))::int AS interested,
  (SELECT count(*) FROM exhibition_visits v JOIN customers c ON c.id = v.customer_id
    WHERE v.exhibition_id = @exhibition_id::bigint AND c.card_photo_key = ''
      AND (sqlc.narg(day)::date IS NULL OR (v.first_seen_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date))::int AS no_card,
  (SELECT count(*) FROM exhibition_orders o
    WHERE o.exhibition_id = @exhibition_id::bigint AND o.status <> 'dropped'
      AND (sqlc.narg(day)::date IS NULL OR (o.created_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date))::int AS orders,
  (SELECT COALESCE(sum(l.pieces), 0) FROM exhibition_order_lines l JOIN exhibition_orders o ON o.id = l.order_id
    WHERE o.exhibition_id = @exhibition_id::bigint AND o.status <> 'dropped'
      AND (sqlc.narg(day)::date IS NULL OR (o.created_at AT TIME ZONE @tz::text)::date = sqlc.narg(day)::date))::int AS pieces;

-- name: CustomerOrderSummaries :many
-- A customer's exhibition orders for the reception summary, newest first: what was asked for as
-- "code × pieces purity" lines, the pieces in all, and the exhibition. No prices or weights.
SELECT o.id, o.number, o.status, o.created_at, e.name AS exhibition_name,
       COALESCE((SELECT sum(l.pieces) FROM exhibition_order_lines l WHERE l.order_id = o.id), 0)::int AS pieces,
       COALESCE((SELECT string_agg(l.design_code || ' × ' || l.pieces || ' ' || l.purity, ', ' ORDER BY l.position)
                 FROM exhibition_order_lines l WHERE l.order_id = o.id), '')::text AS items
FROM exhibition_orders o JOIN exhibitions e ON e.id = o.exhibition_id
WHERE o.customer_id = $1
ORDER BY o.seq DESC
LIMIT sqlc.arg(lim);

-- name: AddStallAsset :one
INSERT INTO stall_assets (exhibition_id, title, media_key, media_type, created_by)
VALUES (@exhibition_id, @title, @media_key, @media_type, @created_by) RETURNING *;

-- name: GetStallAsset :one
SELECT * FROM stall_assets WHERE id = $1;

-- name: DeleteStallAsset :one
DELETE FROM stall_assets WHERE id = $1 RETURNING *;

-- name: ListStallAssets :many
-- An exhibition's own assets first, then the defaults (no exhibition), each in the order added. With
-- only_defaults, the defaults alone.
SELECT * FROM stall_assets
WHERE (sqlc.arg(only_defaults)::boolean AND exhibition_id IS NULL)
   OR (NOT sqlc.arg(only_defaults)::boolean AND (exhibition_id = sqlc.arg(exhibition_id)::bigint OR exhibition_id IS NULL))
ORDER BY exhibition_id IS NULL, id;

-- name: CustomerCities :many
-- The cities already typed for customers, for the city field's suggestions: spaces trimmed, one row per
-- city whatever its capitals, spelled the way it was typed most often, most used first.
SELECT city, uses FROM (
  SELECT DISTINCT ON (lower(city)) city, (sum(n) OVER (PARTITION BY lower(city)))::int AS uses
  FROM (SELECT btrim(regexp_replace(city, '\s+', ' ', 'g')) AS city, count(*) AS n FROM customers
        WHERE btrim(city) <> '' GROUP BY 1) g
  ORDER BY lower(city), n DESC, city
) t
ORDER BY uses DESC, city
LIMIT sqlc.arg(lim);

-- name: SetCustomerChatField :one
-- One answer from the WhatsApp chat: only the field asked for changes.
UPDATE customers SET
    name = CASE WHEN @field::text = 'name' THEN @value::text ELSE name END,
    shop_name = CASE WHEN @field::text = 'shop' THEN @value::text ELSE shop_name END,
    city = CASE WHEN @field::text = 'city' THEN @value::text ELSE city END
WHERE id = @id RETURNING *;

-- name: AddOrderPhoto :exec
INSERT INTO exhibition_order_photos (key, media_type, exhibition_id, created_by) VALUES ($1, $2, $3, $4);

-- name: GetOrderPhoto :one
SELECT * FROM exhibition_order_photos WHERE key = $1;

-- name: CreateRequestedOrder :one
-- An order request a visitor sent from their design link; staff confirm it later.
INSERT INTO exhibition_orders (seq, number, exhibition_id, customer_id, notes, status, link_id)
VALUES ($1, $2, $3, $4, $5, 'requested', $6) RETURNING *;

-- name: CreateDesignLink :one
INSERT INTO customer_design_links (token_hash, customer_id, exhibition_id, category_ids, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListCustomerDesignLinks :many
SELECT l.*, e.name AS exhibition_name FROM customer_design_links l JOIN exhibitions e ON e.id = l.exhibition_id
WHERE l.customer_id = $1 ORDER BY l.created_at DESC, l.id DESC LIMIT 20;

-- name: GetDesignLink :one
SELECT * FROM customer_design_links WHERE id = $1;

-- name: GetDesignLinkByHash :one
SELECT * FROM customer_design_links WHERE token_hash = $1;

-- name: MarkDesignLinkOpened :exec
UPDATE customer_design_links SET opened_at = now(), opens = opens + 1 WHERE id = $1;

-- name: CountDesignLinkRequest :one
-- Takes one of the link's order requests; none left gives no row.
UPDATE customer_design_links SET requests = requests + 1 WHERE id = $1 AND requests < sqlc.arg(max_requests)::int
RETURNING requests;

-- name: RevokeDesignLink :one
UPDATE customer_design_links SET revoked_at = COALESCE(revoked_at, now()) WHERE id = $1 RETURNING *;

-- name: ListLinkDesigns :many
-- What a visitor's link shows: designs of the chosen categories, with a cover thumbnail. No CAD files,
-- costing, stone data or weights.
SELECT d.id, d.code, d.name, d.size, COALESCE(m.code, '')::text AS locked_alloy, c.name AS category,
       COALESCE((SELECT dm.thumb_key FROM design_media dm
                 WHERE dm.design_id = d.id AND dm.kind = 'image' AND dm.thumb_key IS NOT NULL
                 ORDER BY dm.is_cover DESC, dm.variation_id NULLS FIRST, dm.position, dm.id LIMIT 1), '')::text AS thumb_key
FROM master_designs d
JOIN categories c ON c.id = d.category_id
LEFT JOIN metals m ON m.id = d.locked_metal_id
WHERE d.deleted_at IS NULL AND d.category_id = ANY(sqlc.arg(category_ids)::bigint[])
ORDER BY c.name, d.code
LIMIT sqlc.arg(lim);

-- name: ListCategoryNames :many
SELECT id, name FROM categories WHERE id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY name;

-- name: GetCustomerOutboxItem :one
SELECT id, kind, status, error, created_at, sent_at FROM whatsapp_outbox WHERE id = @id AND customer_id = @customer_id;

-- name: RequeueFailedOutbox :one
-- Staff send a failed message again by hand; nothing is tried again on its own.
UPDATE whatsapp_outbox SET status = 'queued', error = '', results = '{}', sent_at = NULL
WHERE id = @id AND customer_id = @customer_id AND status = 'failed'
RETURNING id, kind, status, error, created_at, sent_at;
