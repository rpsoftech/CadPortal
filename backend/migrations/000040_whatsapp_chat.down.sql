DELETE FROM app_settings WHERE key = 'whatsapp_api_version';
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required', 'firm_name', 'firm_short_name', 'modules_off',
    'brand_color', 'brand_text_color', 'order_prefix', 'exhibition_order_prefix'));
DROP INDEX whatsapp_messages_wa_id_idx;
ALTER TABLE whatsapp_messages DROP COLUMN wa_message_id, DROP COLUMN exhibition_id;
DELETE FROM whatsapp_messages WHERE kind = 'chat';
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link'));
ALTER TABLE whatsapp_outbox DROP COLUMN bot_ref, DROP COLUMN media_urls;
DELETE FROM whatsapp_outbox WHERE kind = 'chat';
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link'));
UPDATE exhibition_visits SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE exhibition_visits DROP CONSTRAINT exhibition_visits_source_check;
ALTER TABLE exhibition_visits ADD CONSTRAINT exhibition_visits_source_check CHECK (source IN ('staff', 'visitor_form'));
UPDATE customers SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE customers DROP CONSTRAINT customers_source_check;
ALTER TABLE customers ADD CONSTRAINT customers_source_check CHECK (source IN ('staff', 'visitor_form', 'import'));
