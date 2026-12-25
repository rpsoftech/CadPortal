-- A design can be locked to one alloy (melting): orders for it take only that alloy, and its weight
-- tag shows only that alloy's weight. NULL lets any alloy be picked.
ALTER TABLE master_designs ADD COLUMN locked_metal_id bigint REFERENCES metals (id) ON DELETE SET NULL;
