-- Salva a cotação por distância no carrinho e permite checkout sem área de bairro.
-- migrate: disable-foreign-keys
ALTER TABLE carts ADD COLUMN delivery_quote_json TEXT NOT NULL DEFAULT '';

CREATE TABLE checkout_sessions_new (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash         TEXT NOT NULL UNIQUE,
    customer_id        INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    cart_id            INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    cart_version       INTEGER NOT NULL,
    area_id            INTEGER REFERENCES delivery_areas(id) ON DELETE RESTRICT,
    address_json       TEXT NOT NULL,
    subtotal_cents     INTEGER NOT NULL CHECK (subtotal_cents >= 0),
    delivery_fee_cents INTEGER NOT NULL CHECK (delivery_fee_cents >= 0),
    total_cents        INTEGER NOT NULL CHECK (total_cents >= 0),
    expires_at         TEXT NOT NULL,
    used_at            TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL
) STRICT;

INSERT INTO checkout_sessions_new (
    id, token_hash, customer_id, cart_id, cart_version, area_id, address_json,
    subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at, created_at
)
SELECT id, token_hash, customer_id, cart_id, cart_version, area_id, address_json,
       subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at, created_at
FROM checkout_sessions;

DROP TABLE checkout_sessions;
ALTER TABLE checkout_sessions_new RENAME TO checkout_sessions;
CREATE INDEX idx_checkout_customer ON checkout_sessions(customer_id, id DESC);
