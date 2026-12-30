-- An order made on a phone without internet (Keyur, Dec 26) carries the phone's own reference, so
-- sending it again after a dropped answer never makes a second order.
ALTER TABLE exhibition_orders ADD COLUMN client_ref text CHECK (client_ref IS NULL OR length(client_ref) BETWEEN 8 AND 64);
CREATE UNIQUE INDEX exhibition_orders_client_ref_idx ON exhibition_orders (client_ref) WHERE client_ref IS NOT NULL;
