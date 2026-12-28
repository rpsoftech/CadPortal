-- Dec 27 (Keyur): an order line can be a photo of a piece with pieces and notes, taken before the
-- design is on the portal; and a stall visitor can get their own link to pick designs and send an
-- order request, which staff then confirm.

-- Photos taken for order lines. A line may point only at a photo taken at the stall.
CREATE TABLE exhibition_order_photos (
    key           text PRIMARY KEY CHECK (key LIKE 'ex-order-photos/%'),
    media_type    text NOT NULL CHECK (media_type IN ('image/jpeg', 'image/png', 'image/webp')),
    exhibition_id bigint NOT NULL REFERENCES exhibitions (id) ON DELETE CASCADE,
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE exhibition_order_lines
    ADD COLUMN photo_key text REFERENCES exhibition_order_photos (key) ON DELETE RESTRICT,
    ADD COLUMN notes text NOT NULL DEFAULT '' CHECK (length(notes) <= 500),
    -- A line is a design, or a photo still waiting for its design code.
    ADD CONSTRAINT exhibition_order_lines_design_or_photo CHECK (design_code <> '' OR photo_key IS NOT NULL);

-- A visitor's own link to the designs of chosen categories. Only a hash of its token is kept.
CREATE TABLE customer_design_links (
    id            bigserial PRIMARY KEY,
    token_hash    text NOT NULL UNIQUE,
    customer_id   bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    exhibition_id bigint NOT NULL REFERENCES exhibitions (id) ON DELETE CASCADE,
    category_ids  bigint[] NOT NULL CHECK (cardinality(category_ids) BETWEEN 1 AND 50),
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    opened_at     timestamptz,
    opens         int NOT NULL DEFAULT 0,
    requests      int NOT NULL DEFAULT 0,
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX customer_design_links_customer_idx ON customer_design_links (customer_id, created_at DESC);

-- An order request sent from a link waits as 'requested' until staff confirm it (asked) or drop it.
ALTER TABLE exhibition_orders DROP CONSTRAINT exhibition_orders_status_check;
ALTER TABLE exhibition_orders ADD CONSTRAINT exhibition_orders_status_check
    CHECK (status IN ('asked', 'dropped', 'requested'));
ALTER TABLE exhibition_orders ADD COLUMN link_id bigint REFERENCES customer_design_links (id) ON DELETE SET NULL;
