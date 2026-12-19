CREATE TABLE IF NOT EXISTS tailscale_chaves (
    id         TEXT PRIMARY KEY,
    descricao  TEXT NOT NULL DEFAULT '',
    criado_por TEXT NOT NULL DEFAULT '',
    criado_em  INTEGER NOT NULL,
    nome_node  TEXT NOT NULL DEFAULT '',
    auto_saida INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS tailscale_historico (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    quem    TEXT NOT NULL,
    quando  INTEGER NOT NULL,
    acao    TEXT NOT NULL,
    maquina TEXT NOT NULL DEFAULT '',
    motivo  TEXT NOT NULL DEFAULT ''
);
