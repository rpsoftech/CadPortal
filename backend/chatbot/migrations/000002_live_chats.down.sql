DELETE FROM chatbot_inbound WHERE number = '';
ALTER TABLE chatbot_inbound DROP CONSTRAINT chatbot_inbound_number_check;
ALTER TABLE chatbot_inbound ADD CONSTRAINT chatbot_inbound_number_check CHECK (number ~ '^[0-9]{8,15}$');
ALTER TABLE chatbot_inbound DROP COLUMN lid;
DROP INDEX chatbot_inbound_conversation_idx;
DROP INDEX chatbot_messages_conversation_idx;
UPDATE chatbot_messages SET delivery = '' WHERE delivery = 'failed';
ALTER TABLE chatbot_messages DROP CONSTRAINT chatbot_messages_delivery_check;
ALTER TABLE chatbot_messages ADD CONSTRAINT chatbot_messages_delivery_check
    CHECK (delivery IN ('', 'sent', 'delivered', 'read'));
