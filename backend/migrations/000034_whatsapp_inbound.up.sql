-- Incoming WhatsApp messages (Keyur, Dec 27). His number was blocked on Dec 26 because people who got
-- messages had not saved it, so the stall turns it round: a visitor scans the chat QR and sends the
-- pre-typed message with the exhibition's code (EXH<id>), the WhatsApp server passes it here, and the
-- portal answers with the welcome and the contact card, then asks the visitor's name, shop and city one
-- at a time. Replies only ever answer a message the visitor sent.
CREATE TABLE whatsapp_inbound (
    id            bigserial PRIMARY KEY,
    -- WhatsApp's own id of the message: a message sent twice is handled once.
    message_id    text NOT NULL UNIQUE CHECK (length(message_id) BETWEEN 1 AND 200),
    -- in: a message to the stall number; out: one the stall number sent (Keyur or staff, by hand).
    direction     text NOT NULL DEFAULT 'in' CHECK (direction IN ('in', 'out')),
    -- The other side: the sender of an incoming message, the receiver of an outgoing one.
    number        text NOT NULL CHECK (number ~ '^[0-9]{8,15}$'),
    sender_name   text NOT NULL DEFAULT '' CHECK (length(sender_name) <= 120),
    body          text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
    sent_at       timestamptz,
    received_at   timestamptz NOT NULL DEFAULT now(),
    customer_id   bigint REFERENCES customers (id) ON DELETE SET NULL,
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL,
    -- What the portal did: started, welcomed, already_welcomed, answer, done, opted_out, ignored,
    -- auto_reply (an auto-reply waits), outgoing.
    handled       text NOT NULL DEFAULT ''
);
CREATE INDEX whatsapp_inbound_customer_idx ON whatsapp_inbound (customer_id, received_at DESC);
CREATE INDEX whatsapp_inbound_number_idx ON whatsapp_inbound (number, direction, received_at DESC);

-- An auto-reply waiting to go to a number that wrote and got no answer yet (Keyur, Dec 27). It goes at
-- due_at unless the stall number answers first; at most one a day per number.
CREATE TABLE whatsapp_autoreply (
    number     text PRIMARY KEY CHECK (number ~ '^[0-9]{8,15}$'),
    since      timestamptz NOT NULL,
    due_at     timestamptz NOT NULL
);

-- The question a visitor's chat waits on. One open chat per customer; it is removed when the last
-- answer comes, and answers that come days later are left alone.
CREATE TABLE whatsapp_chats (
    customer_id   bigint PRIMARY KEY REFERENCES customers (id) ON DELETE CASCADE,
    exhibition_id bigint NOT NULL REFERENCES exhibitions (id) ON DELETE CASCADE,
    step          text NOT NULL CHECK (step IN ('name', 'shop', 'city')),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- Per exhibition: the chat answers only when switched on, from the first day to the last plus a few
-- days for late scans (Keyur, Dec 27: "so it won't affect my regular day-to-day life"). Its questions
-- are an ordered list ([{"field": "name", "text": "May we have your name?"}], fields name, shop, city);
-- an empty list and an empty closing line use the Settings default, then the built-in wording.
ALTER TABLE exhibitions
    ADD COLUMN chat_on            boolean NOT NULL DEFAULT false,
    ADD COLUMN chat_extra_days    int NOT NULL DEFAULT 0 CHECK (chat_extra_days BETWEEN 0 AND 30),
    ADD COLUMN chat_questions     jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(chat_questions) = 'array'),
    ADD COLUMN chat_done_template text NOT NULL DEFAULT '' CHECK (length(chat_done_template) <= 1000);

ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required',
    'whatsapp_inbound_secret', 'chat_questions', 'chat_done_template',
    'auto_reply_on', 'auto_reply_wait_seconds', 'auto_reply_template'));

-- A customer or a visit can now come from a WhatsApp message, and the chat's questions are messages.
ALTER TABLE customers DROP CONSTRAINT customers_source_check;
ALTER TABLE customers ADD CONSTRAINT customers_source_check CHECK (source IN ('staff', 'visitor_form', 'import', 'whatsapp'));
ALTER TABLE exhibition_visits DROP CONSTRAINT exhibition_visits_source_check;
ALTER TABLE exhibition_visits ADD CONSTRAINT exhibition_visits_source_check CHECK (source IN ('staff', 'visitor_form', 'whatsapp'));
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'chat', 'auto_reply'));
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'chat', 'auto_reply'));
