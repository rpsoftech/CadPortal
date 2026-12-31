-- Bare billing: estimate slips (never a tax invoice). Sale, purchase and opening stock share one line
-- format. Documents are cancelled, never deleted. Names (party, item, category) are snapshots, so a
-- document stays readable when a customer, design or category goes away.

-- One counter row per kind gives gap-free numbers: the row lock is held until the creating transaction
-- ends, so concurrent creators queue up and a rollback hands the number back.
CREATE TABLE billing_numbering (
    kind     text PRIMARY KEY CHECK (kind IN ('sale', 'purchase', 'opening')),
    next_seq int NOT NULL DEFAULT 0
);
INSERT INTO billing_numbering (kind) VALUES ('sale'), ('purchase'), ('opening');

CREATE TABLE billing_docs (
    id           bigserial PRIMARY KEY,
    kind         text NOT NULL CHECK (kind IN ('sale', 'purchase', 'opening')),
    seq          int NOT NULL,
    number       text NOT NULL UNIQUE,
    -- Set by the caller, so a create sent again after a lost answer finds the document it made.
    client_ref   text UNIQUE CHECK (client_ref ~ '^[A-Za-z0-9-]{1,64}$'),
    doc_date     date NOT NULL,
    customer_id  bigint REFERENCES customers (id) ON DELETE SET NULL,
    party_name   text NOT NULL DEFAULT '' CHECK (length(party_name) <= 200),
    party_mobile text NOT NULL DEFAULT '' CHECK (length(party_mobile) <= 30),
    notes        text NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
    created_by   bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, seq),
    UNIQUE (id, kind),
    -- Opening stock has no party; a sale or purchase always names one.
    CHECK (CASE WHEN kind = 'opening' THEN party_name = '' AND party_mobile = '' AND customer_id IS NULL
                ELSE btrim(party_name) <> '' END)
);
CREATE INDEX billing_docs_created_idx ON billing_docs (created_at DESC, id DESC);
CREATE INDEX billing_docs_customer_idx ON billing_docs (customer_id) WHERE customer_id IS NOT NULL;

CREATE TRIGGER billing_docs_set_updated_at BEFORE UPDATE ON billing_docs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE billing_lines (
    id             bigserial PRIMARY KEY,
    doc_id         bigint NOT NULL,
    kind           text NOT NULL,     -- the document's kind, so opening stock rules can be checked here
    position       int NOT NULL CHECK (position > 0),
    design_id      bigint REFERENCES master_designs (id) ON DELETE SET NULL,
    design_code    text NOT NULL DEFAULT '',
    item_name      text NOT NULL CHECK (length(item_name) BETWEEN 1 AND 200),
    category_id    bigint REFERENCES categories (id) ON DELETE SET NULL,
    category_name  text NOT NULL DEFAULT '',
    pieces         int CHECK (pieces > 0),
    purity         text NOT NULL DEFAULT '' CHECK (length(purity) <= 20),
    metal          text NOT NULL CHECK (metal IN ('gold', 'silver')),
    gross_weight_g numeric(12, 3) NOT NULL CHECK (gross_weight_g > 0),
    net_weight_g   numeric(12, 3) NOT NULL CHECK (net_weight_g > 0),
    touch          numeric(6, 3) NOT NULL CHECK (touch > 0 AND touch <= 100),
    wastage_pct    numeric(6, 3) NOT NULL DEFAULT 0 CHECK (wastage_pct >= 0 AND wastage_pct <= 100),
    labour_type    text NOT NULL CHECK (labour_type IN ('per_gram', 'fine', 'percent', 'fixed')),
    labour_value   numeric(14, 3) NOT NULL DEFAULT 0 CHECK (labour_value >= 0),
    fine_g         numeric(12, 3) NOT NULL CHECK (fine_g >= 0),
    labour_rs      numeric(16, 2) NOT NULL CHECK (labour_rs >= 0),
    UNIQUE (doc_id, position),
    FOREIGN KEY (doc_id, kind) REFERENCES billing_docs (id, kind) ON DELETE CASCADE,
    CHECK (net_weight_g <= gross_weight_g),
    CHECK (kind <> 'opening' OR (category_name <> '' AND pieces IS NOT NULL))
);
CREATE INDEX billing_lines_design_idx ON billing_lines (design_id) WHERE design_id IS NOT NULL;
CREATE INDEX billing_lines_category_idx ON billing_lines (category_id) WHERE category_id IS NOT NULL;
