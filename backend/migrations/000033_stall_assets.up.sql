-- Pictures reception shows visitors at the stall (Keyur, Dec 26): each is a label and an image, such as a
-- QR code for the announcement group, for saving our contact card, or for a WhatsApp chat with us. An
-- asset with no exhibition is a default shown at every exhibition. Admins add and remove them.
CREATE TABLE stall_assets (
    id            bigserial PRIMARY KEY,
    exhibition_id bigint REFERENCES exhibitions (id) ON DELETE CASCADE,
    title         text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    media_key     text NOT NULL CHECK (media_key <> ''),
    media_type    text NOT NULL,
    created_by    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stall_assets_exhibition_idx ON stall_assets (exhibition_id, id);
