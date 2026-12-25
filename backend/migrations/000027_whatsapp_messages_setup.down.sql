DELETE FROM whatsapp_messages WHERE kind IN ('contact_card', 'liked_designs', 'top_designs');
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check CHECK (kind IN ('order', 'greeting', 'otp'));
DROP TABLE whatsapp_outbox;
ALTER TABLE customers DROP COLUMN whatsapp_opt_out;
DELETE FROM app_settings WHERE key NOT IN ('whatsapp_api_url', 'whatsapp_api_token', 'public_base_url');
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN ('whatsapp_api_url', 'whatsapp_api_token', 'public_base_url'));
ALTER TABLE exhibitions DROP COLUMN otp_template, DROP COLUMN welcome_template, DROP COLUMN contact_name, DROP COLUMN contact_numbers;
