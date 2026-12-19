CREATE TABLE IF NOT EXISTS node_falhas_hora (
    node_hash       TEXT NOT NULL,
    hora            INTEGER NOT NULL,
    sucessos        INTEGER NOT NULL DEFAULT 0,
    falhas          INTEGER NOT NULL DEFAULT 0,
    falhas_probe    INTEGER NOT NULL DEFAULT 0,
    ultimo_erro     TEXT NOT NULL DEFAULT '',
    ultima_falha_em INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (node_hash, hora)
);
CREATE INDEX IF NOT EXISTS idx_node_falhas_hora ON node_falhas_hora(hora);
