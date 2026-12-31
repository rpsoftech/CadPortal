-- The portal's side of the WhatsApp chat bot (Keyur, Dec 27). The bot itself is a separate module with
-- its own tables (backend/chatbot); here only what the portal keeps of its own.

-- A customer or a visit can come from the bot's chat.
ALTER TABLE customers DROP CONSTRAINT customers_source_check;
ALTER TABLE customers ADD CONSTRAINT customers_source_check CHECK (source IN ('staff', 'visitor_form', 'import', 'whatsapp'));
ALTER TABLE exhibition_visits DROP CONSTRAINT exhibition_visits_source_check;
ALTER TABLE exhibition_visits ADD CONSTRAINT exhibition_visits_source_check CHECK (source IN ('staff', 'visitor_form', 'whatsapp'));

-- The bot's messages go through the same send queue: its own kind, the bot's reference for the message
-- (to give the bot WhatsApp's id once sent), and pictures by their web addresses. design_link (migration
-- 000035, CAD portal PR 174) and the Settings keys of 000036 and 000039 (CAD portal PRs 175 and 210) stay allowed.
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link', 'chat'));
ALTER TABLE whatsapp_outbox
    ADD COLUMN bot_ref    text NOT NULL DEFAULT '' CHECK (length(bot_ref) <= 40),
    ADD COLUMN media_urls text[] NOT NULL DEFAULT '{}' CHECK (cardinality(media_urls) <= 30);
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link', 'chat'));

-- Each sent message keeps WhatsApp's id of it, where the send answer gives one, so a copy the WhatsApp
-- server reports back is known as the portal's own.
ALTER TABLE whatsapp_messages
    ADD COLUMN wa_message_id text NOT NULL DEFAULT '' CHECK (length(wa_message_id) <= 200),
    ADD COLUMN exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL;
CREATE INDEX whatsapp_messages_wa_id_idx ON whatsapp_messages (wa_message_id) WHERE wa_message_id <> '';

-- The WhatsApp server API version sends use (Settings): v1 answers true or false, v2 the message id.
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required', 'firm_name', 'firm_short_name', 'modules_off',
    'brand_color', 'brand_text_color', 'order_prefix', 'exhibition_order_prefix', 'whatsapp_api_version'));
