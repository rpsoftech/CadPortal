-- For the live view of a chat: a message the host could not send says so, and a chat's own messages are
-- found without reading the whole table.
ALTER TABLE chatbot_messages DROP CONSTRAINT chatbot_messages_delivery_check;
ALTER TABLE chatbot_messages ADD CONSTRAINT chatbot_messages_delivery_check
    CHECK (delivery IN ('', 'failed', 'sent', 'delivered', 'read'));
CREATE INDEX chatbot_messages_conversation_idx ON chatbot_messages (conversation_id, id);
CREATE INDEX chatbot_inbound_conversation_idx ON chatbot_inbound (conversation_id, id);

-- WhatsApp can hide a person's phone number and give only its own id for them (a LID). Such a message is
-- kept without a number, and a later one that has both tells whose LID it is.
ALTER TABLE chatbot_inbound ADD COLUMN lid text NOT NULL DEFAULT '' CHECK (lid ~ '^([0-9]{1,30}@lid)?$');
ALTER TABLE chatbot_inbound DROP CONSTRAINT chatbot_inbound_number_check;
ALTER TABLE chatbot_inbound ADD CONSTRAINT chatbot_inbound_number_check
    CHECK (number ~ '^[0-9]{8,15}$' OR (number = '' AND lid <> ''));
CREATE INDEX chatbot_inbound_lid_idx ON chatbot_inbound (lid, id DESC) WHERE lid <> '';
