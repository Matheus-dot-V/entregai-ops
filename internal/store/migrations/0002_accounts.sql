-- Contas administrativas, sessões, clientes, conversas, bloqueios,
-- auditoria e orçamento de LLM.

CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT NOT NULL COLLATE NOCASE UNIQUE,
    name          TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('operator', 'admin')),
    active        INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version       INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;

CREATE TABLE sessions (
    token_hash    TEXT PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token    TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    expires_at    TEXT NOT NULL,
    step_up_until TEXT NOT NULL DEFAULT '',
    ip            TEXT NOT NULL DEFAULT '',
    user_agent    TEXT NOT NULL DEFAULT '',
    last_seen_at  TEXT NOT NULL
) STRICT;
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

CREATE TABLE login_attempts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    identifier TEXT NOT NULL,
    ip         TEXT NOT NULL DEFAULT '',
    success    INTEGER NOT NULL CHECK (success IN (0, 1)),
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX idx_login_attempts_lookup ON login_attempts(identifier, ip, created_at);

CREATE TABLE customers (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    wa_jid            TEXT NOT NULL UNIQUE,
    phone             TEXT NOT NULL,
    push_name         TEXT NOT NULL DEFAULT '',
    tier              TEXT NOT NULL DEFAULT 'new' CHECK (tier IN ('new', 'known', 'trusted')),
    strikes           INTEGER NOT NULL DEFAULT 0 CHECK (strikes >= 0),
    blocked_until     TEXT NOT NULL DEFAULT '',
    orders_paid       INTEGER NOT NULL DEFAULT 0 CHECK (orders_paid >= 0),
    total_spent_cents INTEGER NOT NULL DEFAULT 0 CHECK (total_spent_cents >= 0),
    created_at        TEXT NOT NULL,
    last_seen_at      TEXT NOT NULL,
    version           INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
) STRICT;
CREATE INDEX idx_customers_phone ON customers(phone);
CREATE INDEX idx_customers_tier ON customers(tier, id DESC);

CREATE TABLE conversations (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    customer_id     INTEGER NOT NULL UNIQUE REFERENCES customers(id) ON DELETE CASCADE,
    mode            TEXT NOT NULL DEFAULT 'ai' CHECK (mode IN ('ai', 'human')),
    unread_count    INTEGER NOT NULL DEFAULT 0 CHECK (unread_count >= 0),
    last_inbound_at TEXT NOT NULL DEFAULT '',
    last_outbound_at TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    version         INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
) STRICT;
CREATE INDEX idx_conversations_mode ON conversations(mode, updated_at DESC);

CREATE TABLE messages (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    wa_message_id   TEXT NOT NULL DEFAULT '',
    direction       TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    author          TEXT NOT NULL CHECK (author IN ('customer', 'bot', 'human', 'system')),
    body            TEXT NOT NULL DEFAULT '',
    media_kind      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL
) STRICT;
CREATE INDEX idx_messages_conversation ON messages(conversation_id, id DESC);

CREATE TABLE processed_messages (
    wa_message_id TEXT PRIMARY KEY,
    customer_id   INTEGER NOT NULL,
    created_at    TEXT NOT NULL
) STRICT;
CREATE INDEX idx_processed_created ON processed_messages(created_at);

CREATE TABLE blocks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    customer_id INTEGER REFERENCES customers(id) ON DELETE SET NULL,
    jid         TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL,
    created_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at  TEXT NOT NULL,
    expires_at  TEXT NOT NULL DEFAULT '',
    revoked_at  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX idx_blocks_phone ON blocks(phone, revoked_at);
CREATE INDEX idx_blocks_jid ON blocks(jid, revoked_at);
CREATE INDEX idx_blocks_customer ON blocks(customer_id, revoked_at);

CREATE TABLE audit_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_type  TEXT NOT NULL CHECK (actor_type IN ('system', 'customer', 'bot', 'human')),
    actor_id    INTEGER NOT NULL DEFAULT 0,
    actor_label TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   INTEGER NOT NULL DEFAULT 0,
    before_json TEXT NOT NULL DEFAULT '',
    after_json  TEXT NOT NULL DEFAULT '',
    ip          TEXT NOT NULL DEFAULT '',
    user_agent  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
) STRICT;
CREATE INDEX idx_audit_created ON audit_log(id DESC);
CREATE INDEX idx_audit_entity ON audit_log(entity_type, entity_id, id DESC);
CREATE INDEX idx_audit_actor ON audit_log(actor_type, actor_id, id DESC);

CREATE TABLE llm_usage (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    day               TEXT NOT NULL,
    customer_id       INTEGER NOT NULL DEFAULT 0,
    tier              TEXT NOT NULL DEFAULT '',
    prompt_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    cost_micros       INTEGER NOT NULL DEFAULT 0 CHECK (cost_micros >= 0),
    created_at        TEXT NOT NULL
) STRICT;
CREATE INDEX idx_llm_usage_day ON llm_usage(day, customer_id);

CREATE TABLE daily_budget (
    day             TEXT PRIMARY KEY,
    spent_micros    INTEGER NOT NULL DEFAULT 0 CHECK (spent_micros >= 0),
    new_spent_micros INTEGER NOT NULL DEFAULT 0 CHECK (new_spent_micros >= 0)
) STRICT;
