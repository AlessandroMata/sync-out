CREATE TABLE IF NOT EXISTS reservas (
    chave      TEXT NOT NULL,
    conta      TEXT NOT NULL,
    node_hash  TEXT NOT NULL,
    saida_tag  TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    criada_em  INTEGER NOT NULL DEFAULT 0,
    expira_em  INTEGER NOT NULL,
    PRIMARY KEY (chave, conta)
);
