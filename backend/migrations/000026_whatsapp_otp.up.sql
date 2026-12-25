-- WhatsApp one-time codes that prove a visitor (or a customer at the stall) owns the number they
-- typed. Only a hash of the code is kept. A checked code gives a short-lived proof, used once when
-- the form or the customer is saved.
ALTER TABLE customers ADD COLUMN whatsapp_verified_at timestamptz;

CREATE TABLE otp_challenges (
    id            bigserial PRIMARY KEY,
    country_code  text NOT NULL,
    mobile        text NOT NULL,
    purpose       text NOT NULL CHECK (purpose IN ('visitor', 'staff')),
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE CASCADE,
    code_hash     text NOT NULL,
    attempts      int NOT NULL DEFAULT 0,
    sent          boolean NOT NULL DEFAULT false,
    client_ip     text NOT NULL DEFAULT '',
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    expires_at    timestamptz NOT NULL,
    verified_at   timestamptz,
    proof_hash    text,
    proof_used_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX otp_challenges_phone_idx ON otp_challenges (country_code, mobile, created_at DESC);
CREATE INDEX otp_challenges_ip_idx ON otp_challenges (client_ip, created_at DESC);
CREATE UNIQUE INDEX otp_challenges_proof_idx ON otp_challenges (proof_hash) WHERE proof_hash IS NOT NULL;

ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check CHECK (kind IN ('order', 'greeting', 'otp'));
