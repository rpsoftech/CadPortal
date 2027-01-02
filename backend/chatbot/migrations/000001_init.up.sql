-- The chat bot module's own tables. None of them refers to a table outside the module: the program that
-- uses the module (the host) links its own records through the text values in contact_ref and key.

-- A flow: what the bot says and asks, as a graph of nodes and edges (see flow.go), and when it answers.
CREATE TABLE chatbot_flows (
    id              bigserial PRIMARY KEY,
    -- The host's name for what the flow belongs to, such as "exhibition:12"; empty for a flow of its own.
    key             text NOT NULL DEFAULT '' CHECK (length(key) <= 120),
    name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    is_on           boolean NOT NULL DEFAULT false,
    -- A first message holding this code (as a word, any capitals) starts the flow; so does one matching
    -- the pattern, if set.
    trigger_code    text NOT NULL DEFAULT '' CHECK (trigger_code ~ '^[A-Za-z0-9_-]{0,40}$'),
    trigger_pattern text NOT NULL DEFAULT '' CHECK (length(trigger_pattern) <= 300),
    -- Whole days, in tz, from starts_on 00:00 to ends_on 23:59:59 plus extra_days; no dates means always.
    starts_on       date,
    ends_on         date,
    extra_days      int NOT NULL DEFAULT 0 CHECK (extra_days BETWEEN 0 AND 30),
    tz              text NOT NULL DEFAULT 'Asia/Kolkata',
    graph           jsonb NOT NULL DEFAULT '{"start": "", "nodes": [], "edges": []}' CHECK (jsonb_typeof(graph) = 'object'),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (starts_on IS NULL OR ends_on IS NULL OR ends_on >= starts_on)
);
CREATE UNIQUE INDEX chatbot_flows_key_idx ON chatbot_flows (key) WHERE key <> '';
CREATE UNIQUE INDEX chatbot_flows_code_idx ON chatbot_flows (upper(trigger_code)) WHERE trigger_code <> '';

-- One person's way through a flow. One active conversation per number.
CREATE TABLE chatbot_conversations (
    id            bigserial PRIMARY KEY,
    flow_id       bigint NOT NULL REFERENCES chatbot_flows (id) ON DELETE CASCADE,
    number        text NOT NULL CHECK (number ~ '^[0-9]{8,15}$'),
    contact_ref   text NOT NULL DEFAULT '',
    -- paused: handed to staff; the bot stays quiet until they hand it back.
    status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'done', 'stopped')),
    -- The question it waits on, how many wrong answers it had, and what was answered so far.
    node_id       text NOT NULL DEFAULT '',
    tries         int NOT NULL DEFAULT 0,
    vars          jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(vars) = 'object'),
    followup_sent boolean NOT NULL DEFAULT false,
    test          boolean NOT NULL DEFAULT false, -- run by a test number while the flow was off
    started_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX chatbot_conversations_active_idx ON chatbot_conversations (number) WHERE status IN ('active', 'paused');
CREATE INDEX chatbot_conversations_flow_idx ON chatbot_conversations (flow_id, started_at DESC);

-- Each message the bot asked the host to send, with WhatsApp's id once sent and what the status webhook
-- says of it since.
CREATE TABLE chatbot_messages (
    id              bigserial PRIMARY KEY,
    conversation_id bigint REFERENCES chatbot_conversations (id) ON DELETE SET NULL,
    node_id         text NOT NULL DEFAULT '',
    number          text NOT NULL,
    kind            text NOT NULL CHECK (kind IN ('question', 'message', 'retry', 'follow_up', 'nudge', 'media', 'auto_reply')),
    body            text NOT NULL,
    wa_message_id   text NOT NULL DEFAULT '' CHECK (length(wa_message_id) <= 200),
    delivery        text NOT NULL DEFAULT '' CHECK (delivery IN ('', 'sent', 'delivered', 'read')),
    delivered_at    timestamptz,
    read_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chatbot_messages_wa_idx ON chatbot_messages (wa_message_id) WHERE wa_message_id <> '';
CREATE INDEX chatbot_messages_number_idx ON chatbot_messages (number, created_at DESC);

-- Every message to and from the number, as the WhatsApp server passed it on; a message id is handled once.
CREATE TABLE chatbot_inbound (
    id              bigserial PRIMARY KEY,
    message_id      text NOT NULL UNIQUE CHECK (length(message_id) BETWEEN 1 AND 200),
    direction       text NOT NULL CHECK (direction IN ('in', 'out')),
    number          text NOT NULL CHECK (number ~ '^[0-9]{8,15}$'),
    sender_name     text NOT NULL DEFAULT '' CHECK (length(sender_name) <= 120),
    body            text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
    sent_at         timestamptz,
    received_at     timestamptz NOT NULL DEFAULT now(),
    conversation_id bigint REFERENCES chatbot_conversations (id) ON DELETE SET NULL,
    handled         text NOT NULL DEFAULT ''
);
CREATE INDEX chatbot_inbound_number_idx ON chatbot_inbound (number, direction, received_at DESC);

-- Each step a conversation reached and which way it went, for the drop-off view and the live view.
CREATE TABLE chatbot_steps (
    id              bigserial PRIMARY KEY,
    flow_id         bigint NOT NULL REFERENCES chatbot_flows (id) ON DELETE CASCADE,
    conversation_id bigint NOT NULL REFERENCES chatbot_conversations (id) ON DELETE CASCADE,
    node_id         text NOT NULL,
    -- Which way it went: next, an option or rule id, a check's answer, ok or error, asked, known
    -- (skipped as known), invalid, timeout, handoff or end; and the step it went to.
    branch          text NOT NULL DEFAULT '',
    next_node       text NOT NULL DEFAULT '',
    test            boolean NOT NULL DEFAULT false,
    at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chatbot_steps_flow_idx ON chatbot_steps (flow_id, node_id);

-- What a conversation waits for: a follow-up after a question was read, or the question's time limit.
CREATE TABLE chatbot_timers (
    conversation_id bigint NOT NULL REFERENCES chatbot_conversations (id) ON DELETE CASCADE,
    -- follow_up after a read question, timeout of a question, idle (the nudge), idle_end.
    kind            text NOT NULL CHECK (kind IN ('follow_up', 'timeout', 'idle', 'idle_end')),
    node_id         text NOT NULL,
    since           timestamptz NOT NULL,
    due_at          timestamptz NOT NULL,
    PRIMARY KEY (conversation_id, kind)
);
CREATE INDEX chatbot_timers_due_idx ON chatbot_timers (due_at);

-- An auto-reply waiting for a number that wrote outside any flow and got no answer yet.
CREATE TABLE chatbot_autoreply (
    number text PRIMARY KEY CHECK (number ~ '^[0-9]{8,15}$'),
    since  timestamptz NOT NULL,
    due_at timestamptz NOT NULL
);

-- Numbers that replied STOP. Writing a flow's code again takes it back.
CREATE TABLE chatbot_optouts (
    number text PRIMARY KEY CHECK (number ~ '^[0-9]{8,15}$'),
    at     timestamptz NOT NULL DEFAULT now()
);

-- The module's settings: the webhook secret (only its SHA-256 and last 4 characters) and the auto-reply.
CREATE TABLE chatbot_settings (
    key   text PRIMARY KEY CHECK (key IN ('secret_hash', 'secret_last4', 'auto_reply_on', 'auto_reply_wait_seconds',
                                          'auto_reply_text', 'api_hosts', 'handoff_numbers', 'handoff_alert')),
    value text NOT NULL
);

-- Secrets an API step sends (an API key, say), sealed with the key the host gives the module. They are
-- never shown again; the editor sees only their names.
CREATE TABLE chatbot_secrets (
    name       text PRIMARY KEY CHECK (name ~ '^[A-Za-z0-9_-]{1,40}$'),
    sealed     text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
