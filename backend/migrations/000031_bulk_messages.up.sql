-- Messages an admin writes to many visitors at once. Each visitor gets their own queued row (the
-- wording can hold their name), and the rows of one send share a batch, so it can be cancelled
-- while it is still waiting.
ALTER TABLE whatsapp_outbox ADD COLUMN batch text NOT NULL DEFAULT '';
CREATE INDEX whatsapp_outbox_batch_idx ON whatsapp_outbox (batch) WHERE batch <> '';
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
