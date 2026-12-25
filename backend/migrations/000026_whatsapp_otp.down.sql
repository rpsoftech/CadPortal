DELETE FROM whatsapp_messages WHERE kind = 'otp';
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check CHECK (kind IN ('order', 'greeting'));
DROP TABLE otp_challenges;
ALTER TABLE customers DROP COLUMN whatsapp_verified_at;
