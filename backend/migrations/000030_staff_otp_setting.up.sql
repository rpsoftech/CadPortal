-- A switch on the Settings screen: staff must check a new customer's number with a WhatsApp code
-- (no skip button). Off, the default, staff may save without the code and the customer is marked
-- as not checked.
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required'));

-- Per exhibition: whether the contact card (.vcf) follows the welcome message.
ALTER TABLE exhibitions ADD COLUMN contact_card boolean NOT NULL DEFAULT true;
-- An exhibition's own contact card file (.vcf), sent as it is in place of the generated card.
ALTER TABLE exhibitions ADD COLUMN contact_vcf bytea CHECK (octet_length(contact_vcf) <= 102400),
    ADD COLUMN contact_vcf_name text NOT NULL DEFAULT '' CHECK (length(contact_vcf_name) <= 120);
