-- Cardápio, estoque, áreas de entrega e configuração única da loja.

CREATE TABLE categories (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    position   INTEGER NOT NULL DEFAULT 0,
    active     INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version    INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX idx_categories_position ON categories(position, id);

CREATE TABLE items (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0),
    stock_qty   INTEGER NOT NULL DEFAULT 0 CHECK (stock_qty >= 0),
    track_stock INTEGER NOT NULL DEFAULT 1 CHECK (track_stock IN (0, 1)),
    active      INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    position    INTEGER NOT NULL DEFAULT 0,
    image_url   TEXT NOT NULL DEFAULT '',
    version     INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE INDEX idx_items_category ON items(category_id, position, id);
CREATE INDEX idx_items_active ON items(active, id);

CREATE TABLE item_aliases (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id    INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    alias      TEXT NOT NULL,
    normalized TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX ux_item_aliases ON item_aliases(item_id, normalized);
CREATE INDEX idx_item_aliases_norm ON item_aliases(normalized);

CREATE TABLE item_extras (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id     INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0),
    active      INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    max_qty     INTEGER NOT NULL DEFAULT 1 CHECK (max_qty >= 1 AND max_qty <= 10)
) STRICT;
CREATE INDEX idx_item_extras_item ON item_extras(item_id);

CREATE TABLE stock_movements (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id     INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    delta       INTEGER NOT NULL,
    before_qty  INTEGER NOT NULL CHECK (before_qty >= 0),
    after_qty   INTEGER NOT NULL CHECK (after_qty >= 0),
    reason      TEXT NOT NULL,
    actor_type  TEXT NOT NULL,
    actor_id    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL
) STRICT;
CREATE INDEX idx_stock_movements_item ON stock_movements(item_id, id DESC);

CREATE TABLE delivery_areas (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL,
    cep_prefixes    TEXT NOT NULL DEFAULT '',
    fee_cents       INTEGER NOT NULL CHECK (fee_cents >= 0),
    eta_min_minutes INTEGER NOT NULL DEFAULT 30 CHECK (eta_min_minutes >= 0),
    eta_max_minutes INTEGER NOT NULL DEFAULT 50 CHECK (eta_max_minutes >= 0),
    min_order_cents INTEGER NOT NULL DEFAULT 0 CHECK (min_order_cents >= 0),
    active          INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version         INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    deleted_at      TEXT NOT NULL DEFAULT '',
    CHECK (eta_max_minutes >= eta_min_minutes)
) STRICT;
CREATE INDEX idx_delivery_areas_active ON delivery_areas(active, name);

CREATE TABLE delivery_area_versions (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    area_id       INTEGER NOT NULL REFERENCES delivery_areas(id) ON DELETE CASCADE,
    version       INTEGER NOT NULL,
    snapshot_json TEXT NOT NULL,
    created_by    INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX ux_delivery_area_versions ON delivery_area_versions(area_id, version);

CREATE TABLE store_settings (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    store_name      TEXT NOT NULL,
    pix_key         TEXT NOT NULL DEFAULT '',
    pix_holder      TEXT NOT NULL DEFAULT '',
    min_order_cents INTEGER NOT NULL DEFAULT 0 CHECK (min_order_cents >= 0),
    prep_time_min   INTEGER NOT NULL DEFAULT 30 CHECK (prep_time_min >= 0),
    open_override   TEXT NOT NULL DEFAULT 'auto' CHECK (open_override IN ('auto', 'open', 'closed')),
    hours_json      TEXT NOT NULL,
    messages_json   TEXT NOT NULL,
    version         INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    updated_at      TEXT NOT NULL
) STRICT;

INSERT INTO store_settings (
    id, store_name, pix_key, pix_holder, min_order_cents, prep_time_min,
    open_override, hours_json, messages_json, version, updated_at
) VALUES (
    1, 'Entregaí', '', '', 3000, 35, 'auto',
    '{"sun":{"enabled":true,"open":"18:00","close":"23:30"},"mon":{"enabled":true,"open":"18:00","close":"23:30"},"tue":{"enabled":true,"open":"18:00","close":"23:30"},"wed":{"enabled":true,"open":"18:00","close":"23:30"},"thu":{"enabled":true,"open":"18:00","close":"23:30"},"fri":{"enabled":true,"open":"18:00","close":"23:59"},"sat":{"enabled":true,"open":"18:00","close":"23:59"}}',
    '{"greeting":"Olá! Sou o atendente virtual da {loja}. Posso mostrar o cardápio, montar seu pedido e calcular a entrega. O que você deseja?","closed":"A loja está fechada no momento. Você pode ver o cardápio, mas não consigo fechar pedidos agora.","payment_pending":"Recebi seu comprovante! Ele será analisado por uma pessoa da loja. Assim que for confirmado, avisaremos por aqui.","fallback":"Desculpe, não entendi. Posso mostrar o cardápio, montar seu pedido, calcular a entrega e registrar o pagamento.","human_handoff":"Tudo bem, chamei uma pessoa da loja para continuar o atendimento por aqui.","receipt_missing":"Para analisar o pagamento, envie a foto ou o PDF do comprovante PIX por aqui.","order_expired":"Seu pedido expirou porque o pagamento não foi enviado a tempo. Se ainda quiser, posso montar outro pedido.","rate_limited":"Você enviou muitas mensagens em pouco tempo. Aguarde alguns instantes e tente novamente.","blocked":"Não consigo continuar este atendimento.","budget_exhausted":"O atendimento automático está temporariamente indisponível. Tente novamente mais tarde ou fale com a loja."}',
    1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
);
