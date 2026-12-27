DELETE FROM whatsapp_messages WHERE kind IN ('chat', 'auto_reply');
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
DELETE FROM whatsapp_outbox WHERE kind IN ('chat', 'auto_reply');
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
UPDATE exhibition_visits SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE exhibition_visits DROP CONSTRAINT exhibition_visits_source_check;
ALTER TABLE exhibition_visits ADD CONSTRAINT exhibition_visits_source_check CHECK (source IN ('staff', 'visitor_form'));
UPDATE customers SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE customers DROP CONSTRAINT customers_source_check;
ALTER TABLE customers ADD CONSTRAINT customers_source_check CHECK (source IN ('staff', 'visitor_form', 'import'));
DELETE FROM app_settings WHERE key IN ('whatsapp_inbound_secret', 'chat_questions', 'chat_done_template',
    'auto_reply_on', 'auto_reply_wait_seconds', 'auto_reply_template');
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required'));
ALTER TABLE exhibitions DROP COLUMN chat_on, DROP COLUMN chat_extra_days,
    DROP COLUMN chat_questions, DROP COLUMN chat_done_template;
DROP TABLE whatsapp_autoreply;
DROP TABLE whatsapp_chats;
DROP TABLE whatsapp_inbound;
