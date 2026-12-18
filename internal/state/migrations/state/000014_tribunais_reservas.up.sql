CREATE TABLE IF NOT EXISTS tribunais_config (
    id   INTEGER PRIMARY KEY CHECK (id = 1),
    yaml TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS bloqueios (
    node_hash TEXT NOT NULL,
    chave     TEXT NOT NULL,
    ip        TEXT NOT NULL DEFAULT '',
    ate_ns    INTEGER NOT NULL,
    motivo    TEXT NOT NULL DEFAULT '',
    evidencia TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (node_hash, chave)
);
CREATE TABLE IF NOT EXISTS uso_diario (
    dia       TEXT NOT NULL,
    node_hash TEXT NOT NULL,
    chave     TEXT NOT NULL,
    n         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (dia, node_hash, chave)
);
