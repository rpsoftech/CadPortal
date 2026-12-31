DELETE FROM app_settings WHERE key IN ('brand_color', 'brand_text_color', 'order_prefix', 'exhibition_order_prefix');
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required', 'firm_name', 'firm_short_name', 'modules_off'));
DROP INDEX exhibition_orders_number_prefix_idx;
DROP INDEX orders_number_prefix_idx;
DROP TABLE brand_images;
