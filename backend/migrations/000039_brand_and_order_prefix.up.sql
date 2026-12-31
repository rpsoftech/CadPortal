-- White label: the firm's pictures and colours are settings, like its names. The pictures are small and
-- needed before sign-in, so they live here and travel with the database backup.
CREATE TABLE brand_images (
    kind       text PRIMARY KEY CHECK (kind IN ('paper', 'logo', 'mark', 'icon')),
    png        bytea NOT NULL,
    version    text NOT NULL, -- start of the picture's SHA-256: a new picture gets a new address
    updated_by bigint REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- "Has this kind of order ever used these letters?" is asked while new orders wait, so it must not read
-- the whole table. The expression is the one in the queries.
CREATE INDEX orders_number_prefix_idx ON orders (rtrim(number, '0123456789'));
CREATE INDEX exhibition_orders_number_prefix_idx ON exhibition_orders (rtrim(number, '0123456789'));

-- An order prefix row may hold an empty value: no letters at all. No row means the built-in letters.
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required', 'firm_name', 'firm_short_name', 'modules_off',
    'brand_color', 'brand_text_color', 'order_prefix', 'exhibition_order_prefix'));
