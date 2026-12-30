-- An admin can change a design's number (Keyur, Dec 28: "at least admin should have a right to change
-- that"). Every earlier number is kept here: printed tags and typed codes still find the design, and an
-- earlier number stays taken, so no other design can ever answer to it. Capitals do not count.
CREATE TABLE design_code_history (
    id         bigserial PRIMARY KEY,
    design_id  bigint NOT NULL REFERENCES master_designs (id) ON DELETE CASCADE,
    old_code   text NOT NULL,
    new_code   text NOT NULL,
    changed_by bigint REFERENCES users (id) ON DELETE SET NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX design_code_history_old_idx ON design_code_history (lower(old_code));
CREATE INDEX design_code_history_design_idx ON design_code_history (design_id, id);

-- The firm's names and the module switches are kept on the Settings screen (Keyur, Dec 26).
ALTER TABLE app_settings DROP CONSTRAINT app_settings_key_check;
ALTER TABLE app_settings ADD CONSTRAINT app_settings_key_check CHECK (key IN (
    'whatsapp_api_url', 'whatsapp_api_token', 'public_base_url',
    'otp_template', 'welcome_template', 'contact_name', 'contact_numbers', 'send_interval_seconds',
    'staff_otp_required', 'firm_name', 'firm_short_name', 'modules_off'));

-- The design_link message kind (migration 000035, CAD portal PR 174) is set here too, so this works
-- whichever of the two is deployed first.
ALTER TABLE whatsapp_outbox DROP CONSTRAINT whatsapp_outbox_kind_check;
ALTER TABLE whatsapp_outbox ADD CONSTRAINT whatsapp_outbox_kind_check
    CHECK (kind IN ('greeting', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link'));
ALTER TABLE whatsapp_messages DROP CONSTRAINT whatsapp_messages_kind_check;
ALTER TABLE whatsapp_messages ADD CONSTRAINT whatsapp_messages_kind_check
    CHECK (kind IN ('order', 'greeting', 'otp', 'contact_card', 'liked_designs', 'top_designs', 'bulk', 'design_link'));
