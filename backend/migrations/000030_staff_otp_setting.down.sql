ALTER TABLE exhibitions DROP COLUMN contact_vcf, DROP COLUMN contact_vcf_name;
ALTER TABLE exhibitions DROP COLUMN contact_card;
DELETE FROM app_settings WHERE key = 'staff_otp_required';
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds'));
