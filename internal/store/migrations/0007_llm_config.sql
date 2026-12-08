CREATE TABLE llm_provider_config (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    provider          TEXT NOT NULL,
    base_url          TEXT NOT NULL,
    model             TEXT NOT NULL,
    api_key_ciphertext TEXT NOT NULL DEFAULT '',
    version           INTEGER NOT NULL CHECK (version >= 1),
    updated_by        INTEGER NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    updated_at        TEXT NOT NULL
) STRICT;
