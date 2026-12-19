CREATE TABLE IF NOT EXISTS central_tribunais (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    versao      TEXT NOT NULL DEFAULT '',
    recebido_em INTEGER NOT NULL DEFAULT 0,
    json        TEXT NOT NULL DEFAULT '',
    ultimo_erro TEXT NOT NULL DEFAULT ''
);
