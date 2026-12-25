-- A visiting shop can have several owners or a manager, each with a number. The customer's own
-- number stays on customers; staff add the others here. A number belongs to one customer only,
-- whether as its main number or as a contact (the service checks across both).
CREATE TABLE customer_contacts (
    id                  bigserial PRIMARY KEY,
    customer_id         bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    name                text NOT NULL DEFAULT '' CHECK (length(name) <= 120),
    role                text NOT NULL DEFAULT '' CHECK (role IN ('', 'owner', 'partner', 'manager', 'staff', 'other')),
    country_code        text NOT NULL CHECK (country_code ~ '^[1-9][0-9]{0,3}$'),
    mobile              text NOT NULL CHECK (mobile ~ '^[1-9][0-9]{3,13}$'),
    -- From the WhatsApp server's answer to the last message sent to the number.
    whatsapp_status     text NOT NULL DEFAULT 'unknown' CHECK (whatsapp_status IN ('unknown', 'on_whatsapp', 'not_on_whatsapp')),
    whatsapp_checked_at timestamptz,
    -- Staff matched the number with the shop's visiting card.
    staff_checked_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    staff_checked_at    timestamptz,
    opted_out           boolean NOT NULL DEFAULT false,
    created_by          bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (country_code, mobile)
);
CREATE INDEX customer_contacts_customer_idx ON customer_contacts (customer_id, id);

-- The same marks for the customer's own number, and the visiting card photo.
ALTER TABLE customers
    ADD COLUMN whatsapp_status     text NOT NULL DEFAULT 'unknown' CHECK (whatsapp_status IN ('unknown', 'on_whatsapp', 'not_on_whatsapp')),
    ADD COLUMN whatsapp_checked_at timestamptz,
    ADD COLUMN staff_checked_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN staff_checked_at    timestamptz,
    ADD COLUMN card_photo_key      text NOT NULL DEFAULT '',
    ADD COLUMN card_photo_type     text NOT NULL DEFAULT '';
