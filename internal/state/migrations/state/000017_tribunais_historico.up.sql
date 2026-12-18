CREATE TABLE IF NOT EXISTS tribunais_historico (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    chave  TEXT NOT NULL,
    campo  TEXT NOT NULL,
    antes  TEXT NOT NULL DEFAULT '',
    depois TEXT NOT NULL DEFAULT '',
    motivo TEXT NOT NULL DEFAULT '',
    autor  TEXT NOT NULL DEFAULT '',
    origem TEXT NOT NULL,
    quando INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tribunais_historico_chave ON tribunais_historico (chave, id);

CREATE TABLE IF NOT EXISTS tribunais_estatistica_hora (
    chave     TEXT NOT NULL,
    hora      INTEGER NOT NULL,
    reservas  INTEGER NOT NULL DEFAULT 0,
    recusas   TEXT NOT NULL DEFAULT '{}',
    bloqueios INTEGER NOT NULL DEFAULT 0,
    conexoes  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (chave, hora)
);
