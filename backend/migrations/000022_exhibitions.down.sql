DROP TABLE IF EXISTS whatsapp_messages;
DROP TABLE IF EXISTS exhibition_order_lines;
DROP TABLE IF EXISTS exhibition_orders;
DROP TABLE IF EXISTS exhibition_order_numbering;
DROP TABLE IF EXISTS customer_remarks;
DROP TABLE IF EXISTS exhibition_visits;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS exhibitions;
-- Users given the reception role must be changed (or removed) before this constraint can return.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('admin', 'designer', 'production'));
