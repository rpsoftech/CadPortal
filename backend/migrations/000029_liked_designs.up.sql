-- Designs a visitor liked at the stall, marked by staff, to send them as a list later.
CREATE TABLE customer_liked_designs (
    customer_id   bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    design_id     bigint NOT NULL REFERENCES master_designs (id) ON DELETE CASCADE,
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE SET NULL,
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, design_id)
);
