-- 0001_init.sql
-- Metadados internos do aplicativo (chave/valor). Não guardar segredos aqui.
CREATE TABLE app_meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
