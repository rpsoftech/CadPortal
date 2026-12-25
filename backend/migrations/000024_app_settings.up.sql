-- Settings an admin changes on the Settings screen, so they need no server restart: the WhatsApp HTTP
-- API 2 address and token, and the portal's public address for visitor QR links. Environment variables
-- stay the fallback. A secret (the token) is stored encrypted and never sent back to a browser.
CREATE TABLE app_settings (
    key        text PRIMARY KEY CHECK (key IN ('whatsapp_api_url', 'whatsapp_api_token', 'public_base_url')),
    value      text NOT NULL,
    updated_by bigint REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
