CREATE TABLE IF NOT EXISTS eventos (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    tipo      TEXT NOT NULL,
    saida     TEXT NOT NULL DEFAULT '',
    chave     TEXT NOT NULL DEFAULT '',
    motivo    TEXT NOT NULL DEFAULT '',
    ip_antigo TEXT NOT NULL DEFAULT '',
    ip_novo   TEXT NOT NULL DEFAULT '',
    hash_antigo TEXT NOT NULL DEFAULT '',
    hash_novo   TEXT NOT NULL DEFAULT '',
    quando_ns INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_eventos_tipo_quando ON eventos(tipo, quando_ns);
