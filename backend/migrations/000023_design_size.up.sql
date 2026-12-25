-- A design's size as free text (e.g. "6 inch", "No. 3"), for reference only: it is printed on order
-- slips, day sheets and production orders, and never takes part in codes or uniqueness. An exhibition
-- order line carries its own size, which starts as the design's and may be changed for a custom order.
ALTER TABLE master_designs ADD COLUMN size text NOT NULL DEFAULT '' CHECK (length(size) <= 40);
ALTER TABLE exhibition_order_lines ADD COLUMN size text NOT NULL DEFAULT '' CHECK (length(size) <= 40);
