ALTER TABLE exhibition_orders DROP COLUMN link_id;
DELETE FROM exhibition_orders WHERE status = 'requested';
ALTER TABLE exhibition_orders DROP CONSTRAINT exhibition_orders_status_check;
ALTER TABLE exhibition_orders ADD CONSTRAINT exhibition_orders_status_check CHECK (status IN ('asked', 'dropped'));
DROP TABLE customer_design_links;
-- Photo lines have no design to fall back on, so they go with the columns.
DELETE FROM exhibition_order_lines WHERE design_code = '';
ALTER TABLE exhibition_order_lines
    DROP CONSTRAINT exhibition_order_lines_design_or_photo,
    DROP COLUMN notes,
    DROP COLUMN photo_key;
DROP TABLE exhibition_order_photos;
