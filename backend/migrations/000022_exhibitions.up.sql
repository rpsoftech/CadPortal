-- Exhibitions (GGJS and later ones), the customer list, visits, exhibition orders and the WhatsApp
-- message log. An exhibition order is what a visitor asked for at the stall: internal, before any
-- advance, and kept apart from production orders (orders). No prices or payments are stored here.

-- Stall staff: visitors, customers and exhibition orders, but no CAD files, costing or master data.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('admin', 'designer', 'production', 'reception'));

CREATE TABLE exhibitions (
    id                bigserial PRIMARY KEY,
    name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    place             text NOT NULL DEFAULT '' CHECK (length(place) <= 200),
    starts_on         date NOT NULL,
    ends_on           date NOT NULL CHECK (ends_on >= starts_on),
    announcement_link text NOT NULL DEFAULT '' CHECK (length(announcement_link) <= 500),
    -- The visitor form is reached by /visit/<visitor_token>; the token is random and can be
    -- replaced, which retires printed QR codes. form_open closes the form without changing it.
    visitor_token     text NOT NULL UNIQUE CHECK (length(visitor_token) >= 16),
    form_open         boolean NOT NULL DEFAULT true,
    created_by        bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER exhibitions_set_updated_at BEFORE UPDATE ON exhibitions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One row per customer, shared by every exhibition. mobile is digits only with the country code
-- (919876543210), the same form the WhatsApp API takes, and unique.
CREATE TABLE customers (
    id                  bigserial PRIMARY KEY,
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    mobile              text NOT NULL UNIQUE CHECK (mobile ~ '^[0-9]{8,15}$'),
    city                text NOT NULL DEFAULT '' CHECK (length(city) <= 80),
    shop_name           text NOT NULL DEFAULT '' CHECK (length(shop_name) <= 120),
    customer_type       text NOT NULL DEFAULT '' CHECK (customer_type IN ('', 'retail', 'wholesale')),
    gst_number          text NOT NULL DEFAULT '' CHECK (length(gst_number) <= 20),
    whatsapp_consent    boolean NOT NULL DEFAULT false,
    consent_at          timestamptz,
    first_exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL,
    source              text NOT NULL DEFAULT 'staff' CHECK (source IN ('staff', 'visitor_form', 'import')),
    created_by          bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX customers_name_idx ON customers (lower(name));
CREATE TRIGGER customers_set_updated_at BEFORE UPDATE ON customers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A customer came to an exhibition (once per exhibition; a second scan only moves last_seen_at).
CREATE TABLE exhibition_visits (
    id             bigserial PRIMARY KEY,
    exhibition_id  bigint NOT NULL REFERENCES exhibitions (id) ON DELETE CASCADE,
    customer_id    bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    interest       text NOT NULL DEFAULT '' CHECK (interest IN ('', 'interested', 'not_interested')),
    source         text NOT NULL DEFAULT 'staff' CHECK (source IN ('staff', 'visitor_form')),
    first_seen_at  timestamptz NOT NULL DEFAULT now(),
    last_seen_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (exhibition_id, customer_id)
);
CREATE INDEX exhibition_visits_customer_idx ON exhibition_visits (customer_id);

-- Remarks on a customer, with who and when. Append-only.
CREATE TABLE customer_remarks (
    id            bigserial PRIMARY KEY,
    customer_id   bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL,
    body          text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX customer_remarks_customer_idx ON customer_remarks (customer_id, id);

-- EXO-0001, EXO-0002 ... gap-free across all exhibitions, like order_numbering.
CREATE TABLE exhibition_order_numbering (
    id       boolean PRIMARY KEY DEFAULT true CHECK (id),
    next_seq int NOT NULL DEFAULT 0
);
INSERT INTO exhibition_order_numbering (id) VALUES (true);

CREATE TABLE exhibition_orders (
    id               bigserial PRIMARY KEY,
    seq              int NOT NULL UNIQUE,
    number           text NOT NULL UNIQUE,
    exhibition_id    bigint NOT NULL REFERENCES exhibitions (id) ON DELETE RESTRICT,
    customer_id      bigint NOT NULL REFERENCES customers (id) ON DELETE RESTRICT,
    status           text NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'dropped')),
    notes            text NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    whatsapp_sent_at timestamptz,
    created_by       bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX exhibition_orders_exhibition_idx ON exhibition_orders (exhibition_id, created_at DESC, id DESC);
CREATE INDEX exhibition_orders_customer_idx ON exhibition_orders (customer_id);
CREATE TRIGGER exhibition_orders_set_updated_at BEFORE UPDATE ON exhibition_orders
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A line names a design by its code (kept as written then, so a slip still reads right if the design
-- is later deleted), the pieces and the purity (melting) the customer asked for.
CREATE TABLE exhibition_order_lines (
    id          bigserial PRIMARY KEY,
    order_id    bigint NOT NULL REFERENCES exhibition_orders (id) ON DELETE CASCADE,
    position    int NOT NULL CHECK (position > 0),
    design_id   bigint REFERENCES master_designs (id) ON DELETE SET NULL,
    design_code text NOT NULL,
    design_name text NOT NULL DEFAULT '',
    pieces      int NOT NULL CHECK (pieces BETWEEN 1 AND 100000),
    purity      text NOT NULL CHECK (length(purity) BETWEEN 1 AND 20),
    UNIQUE (order_id, position)
);
CREATE INDEX exhibition_order_lines_design_idx ON exhibition_order_lines (design_id) WHERE design_id IS NOT NULL;

-- Every WhatsApp send attempt, so nobody gets the same message twice and failures are visible.
CREATE TABLE whatsapp_messages (
    id                  bigserial PRIMARY KEY,
    customer_id         bigint REFERENCES customers (id) ON DELETE SET NULL,
    exhibition_order_id bigint REFERENCES exhibition_orders (id) ON DELETE SET NULL,
    kind                text NOT NULL CHECK (kind IN ('order', 'greeting')),
    to_number           text NOT NULL,
    body                text NOT NULL,
    status              text NOT NULL CHECK (status IN ('sent', 'failed')),
    error               text NOT NULL DEFAULT '',
    sent_by             bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX whatsapp_messages_order_idx ON whatsapp_messages (exhibition_order_id) WHERE exhibition_order_id IS NOT NULL;
CREATE INDEX whatsapp_messages_customer_idx ON whatsapp_messages (customer_id, id);
