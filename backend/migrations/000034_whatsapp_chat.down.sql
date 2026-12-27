DROP INDEX whatsapp_messages_wa_id_idx;
ALTER TABLE whatsapp_messages DROP COLUMN wa_message_id, DROP COLUMN exhibition_id;
DELETE FROM whatsapp_messages WHERE kind = 'chat';
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
ALTER TABLE whatsapp_outbox DROP COLUMN bot_ref, DROP COLUMN media_urls;
DELETE FROM whatsapp_outbox WHERE kind = 'chat';
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk'));
UPDATE exhibition_visits SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE exhibition_visits DROP CONSTRAINT exhibition_visits_source_check;
ALTER TABLE exhibition_visits ADD CONSTRAINT exhibition_visits_source_check CHECK (source IN ('staff', 'visitor_form'));
UPDATE customers SET source = 'visitor_form' WHERE source = 'whatsapp';
ALTER TABLE customers DROP CONSTRAINT customers_source_check;
ALTER TABLE customers ADD CONSTRAINT customers_source_check CHECK (source IN ('staff', 'visitor_form', 'import'));
