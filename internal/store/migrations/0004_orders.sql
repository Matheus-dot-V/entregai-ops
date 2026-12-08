-- Carrinho, checkout, pedidos, reservas de estoque, comprovantes e pagamentos.

CREATE TABLE carts (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    customer_id  INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'converted', 'abandoned')),
    area_id      INTEGER REFERENCES delivery_areas(id) ON DELETE SET NULL,
    address_json TEXT NOT NULL DEFAULT '',
    version      INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX ux_carts_open ON carts(customer_id) WHERE status = 'open';
CREATE INDEX idx_carts_customer ON carts(customer_id, id DESC);

CREATE TABLE cart_items (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    cart_id    INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    item_id    INTEGER NOT NULL REFERENCES items(id) ON DELETE RESTRICT,
    qty        INTEGER NOT NULL CHECK (qty > 0 AND qty <= 50),
    notes      TEXT NOT NULL DEFAULT '',
    extras_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX idx_cart_items_cart ON cart_items(cart_id, id);
CREATE INDEX idx_cart_items_item ON cart_items(item_id);

CREATE TABLE checkout_sessions (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash       TEXT NOT NULL UNIQUE,
    customer_id      INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    cart_id          INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    cart_version     INTEGER NOT NULL,
    area_id          INTEGER NOT NULL REFERENCES delivery_areas(id) ON DELETE RESTRICT,
    address_json     TEXT NOT NULL,
    subtotal_cents   INTEGER NOT NULL CHECK (subtotal_cents >= 0),
    delivery_fee_cents INTEGER NOT NULL CHECK (delivery_fee_cents >= 0),
    total_cents      INTEGER NOT NULL CHECK (total_cents >= 0),
    expires_at       TEXT NOT NULL,
    used_at          TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL
) STRICT;
CREATE INDEX idx_checkout_customer ON checkout_sessions(customer_id, id DESC);

CREATE TABLE orders (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    code              TEXT NOT NULL UNIQUE,
    checkout_id       INTEGER NOT NULL UNIQUE REFERENCES checkout_sessions(id) ON DELETE RESTRICT,
    customer_id       INTEGER NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    status            TEXT NOT NULL CHECK (status IN (
        'awaiting_payment', 'payment_review', 'paid_confirmed', 'preparing',
        'out_for_delivery', 'delivered', 'cancelled', 'expired')),
    subtotal_cents    INTEGER NOT NULL CHECK (subtotal_cents >= 0),
    delivery_fee_cents INTEGER NOT NULL CHECK (delivery_fee_cents >= 0),
    total_cents       INTEGER NOT NULL CHECK (total_cents >= 0),
    area_id           INTEGER REFERENCES delivery_areas(id) ON DELETE SET NULL,
    address_json      TEXT NOT NULL DEFAULT '',
    notes             TEXT NOT NULL DEFAULT '',
    payment_method    TEXT NOT NULL DEFAULT 'pix',
    version           INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    expires_at        TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    paid_confirmed_at TEXT NOT NULL DEFAULT '',
    cancelled_at      TEXT NOT NULL DEFAULT '',
    cancel_reason     TEXT NOT NULL DEFAULT '',
    delivered_at      TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX idx_orders_status ON orders(status, id DESC);
CREATE INDEX idx_orders_customer ON orders(customer_id, id DESC);
CREATE INDEX idx_orders_expires ON orders(status, expires_at);

CREATE TABLE order_items (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id         INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    item_id          INTEGER NOT NULL REFERENCES items(id) ON DELETE RESTRICT,
    name             TEXT NOT NULL,
    qty              INTEGER NOT NULL CHECK (qty > 0),
    unit_price_cents INTEGER NOT NULL CHECK (unit_price_cents >= 0),
    extras_json      TEXT NOT NULL DEFAULT '[]',
    notes            TEXT NOT NULL DEFAULT '',
    line_total_cents INTEGER NOT NULL CHECK (line_total_cents >= 0)
) STRICT;
CREATE INDEX idx_order_items_order ON order_items(order_id, id);

CREATE TABLE reservations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id    INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    item_id     INTEGER NOT NULL REFERENCES items(id) ON DELETE RESTRICT,
    qty         INTEGER NOT NULL CHECK (qty > 0),
    status      TEXT NOT NULL DEFAULT 'held' CHECK (status IN ('held', 'confirmed', 'released')),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    released_at TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX idx_reservations_order ON reservations(order_id);
CREATE INDEX idx_reservations_item ON reservations(item_id, status);

CREATE TABLE receipts (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    sha256       TEXT NOT NULL UNIQUE,
    mime         TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL CHECK (size_bytes > 0),
    storage_name TEXT NOT NULL,
    created_at   TEXT NOT NULL
) STRICT;

CREATE TABLE payments (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id        INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    amount_cents    INTEGER NOT NULL CHECK (amount_cents >= 0),
    receipt_id      INTEGER NOT NULL REFERENCES receipts(id) ON DELETE RESTRICT,
    reject_reason   TEXT NOT NULL DEFAULT '',
    reviewed_by     INTEGER REFERENCES users(id) ON DELETE RESTRICT,
    reviewed_at     TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    version         INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
) STRICT;
CREATE INDEX idx_payments_status ON payments(status, id DESC);
CREATE INDEX idx_payments_order ON payments(order_id, id DESC);
CREATE INDEX idx_payments_receipt ON payments(receipt_id);
CREATE UNIQUE INDEX ux_payments_pending_order ON payments(order_id) WHERE status = 'pending';

-- Defesa em profundidade: no banco, um pagamento aprovado precisa de revisor
-- humano. A regra de aplicação (store.ApprovePayment) também exige ator human.
CREATE TRIGGER trg_payments_approved_reviewer
BEFORE UPDATE OF status ON payments
WHEN NEW.status = 'approved' AND NEW.reviewed_by IS NULL
BEGIN
    SELECT RAISE(ABORT, 'pagamento aprovado exige reviewed_by');
END;
