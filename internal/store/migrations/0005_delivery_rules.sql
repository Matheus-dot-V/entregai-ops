-- Faixas de distância, polígonos e configuração do simulador de entrega.
-- As regras por CEP/bairro continuam em delivery_areas; estas tabelas cobrem
-- o modo por distância (mapa esquemático) e serão usadas pelo checkout quando
-- houver uma fonte de distância confiável.

CREATE TABLE delivery_bands (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    name             TEXT NOT NULL,
    max_distance_m   INTEGER NOT NULL CHECK (max_distance_m > 0),
    fee_cents        INTEGER NOT NULL CHECK (fee_cents >= 0),
    min_order_cents  INTEGER NOT NULL DEFAULT 0 CHECK (min_order_cents >= 0),
    free_above_cents INTEGER NOT NULL DEFAULT 0 CHECK (free_above_cents >= 0),
    eta_min_minutes  INTEGER NOT NULL DEFAULT 30 CHECK (eta_min_minutes >= 0),
    eta_max_minutes  INTEGER NOT NULL DEFAULT 50 CHECK (eta_max_minutes >= 0),
    active           INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    position         INTEGER NOT NULL DEFAULT 0,
    version          INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    deleted_at       TEXT NOT NULL DEFAULT '',
    CHECK (eta_max_minutes >= eta_min_minutes)
) STRICT;
CREATE INDEX idx_delivery_bands_active ON delivery_bands(active, max_distance_m);
CREATE UNIQUE INDEX ux_delivery_bands_distance
    ON delivery_bands(max_distance_m) WHERE deleted_at = '';

CREATE TABLE delivery_polygons (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    name             TEXT NOT NULL,
    kind             TEXT NOT NULL DEFAULT 'block' CHECK (kind IN ('block', 'special')),
    points_json      TEXT NOT NULL,
    fee_cents        INTEGER NOT NULL DEFAULT 0 CHECK (fee_cents >= 0),
    min_order_cents  INTEGER NOT NULL DEFAULT 0 CHECK (min_order_cents >= 0),
    free_above_cents INTEGER NOT NULL DEFAULT 0 CHECK (free_above_cents >= 0),
    eta_min_minutes  INTEGER NOT NULL DEFAULT 30 CHECK (eta_min_minutes >= 0),
    eta_max_minutes  INTEGER NOT NULL DEFAULT 50 CHECK (eta_max_minutes >= 0),
    active           INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    version          INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    deleted_at       TEXT NOT NULL DEFAULT '',
    CHECK (eta_max_minutes >= eta_min_minutes)
) STRICT;
CREATE INDEX idx_delivery_polygons_active ON delivery_polygons(active, kind);

CREATE TABLE delivery_config (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    use_areas  INTEGER NOT NULL DEFAULT 1 CHECK (use_areas IN (0, 1)),
    updated_at TEXT NOT NULL
) STRICT;

INSERT INTO delivery_config (id, use_areas, updated_at)
VALUES (1, 1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
