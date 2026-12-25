-- WhatsApp message wording, the contact card and the send queue.
-- Each exhibition may have its own OTP and welcome wording and contact card; empty uses the
-- default on the Settings screen, and that empty uses the portal's built-in wording.
ALTER TABLE exhibitions
    ADD COLUMN otp_template     text NOT NULL DEFAULT '' CHECK (length(otp_template) <= 1000),
    ADD COLUMN welcome_template text NOT NULL DEFAULT '' CHECK (length(welcome_template) <= 4000),
    ADD COLUMN contact_name     text NOT NULL DEFAULT '' CHECK (length(contact_name) <= 120),
    ADD COLUMN contact_numbers  text NOT NULL DEFAULT '' CHECK (length(contact_numbers) <= 300);

ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds'));

-- A customer who asked for no more messages gets no welcome, list or broadcast (codes still go,
-- because they asked for one).
ALTER TABLE customers ADD COLUMN whatsapp_opt_out boolean NOT NULL DEFAULT false;

-- Messages waiting to go out, one at a time with a pause between them, so the WhatsApp number
-- is never used for a burst. Codes do not wait here: they go at once.
CREATE TABLE whatsapp_outbox (
    id            bigserial PRIMARY KEY,
    customer_id   bigint REFERENCES customers (id) ON DELETE CASCADE,
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL,
    kind          text NOT NULL CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs')),
    to_numbers    text[] NOT NULL CHECK (cardinality(to_numbers) BETWEEN 1 AND 50),
    body          text NOT NULL,
    file_name     text NOT NULL DEFAULT '',
    file_data     bytea,
    status        text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed', 'skipped')),
    results       jsonb NOT NULL DEFAULT '{}',
    error         text NOT NULL DEFAULT '',
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    sent_at       timestamptz
);
CREATE INDEX whatsapp_outbox_queued_idx ON whatsapp_outbox (id) WHERE status = 'queued';
CREATE INDEX whatsapp_outbox_customer_idx ON whatsapp_outbox (customer_id, id);

ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs'));
