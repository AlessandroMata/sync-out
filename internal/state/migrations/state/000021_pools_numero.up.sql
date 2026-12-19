CREATE TABLE pools (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    nome      TEXT NOT NULL UNIQUE,
    descricao TEXT NOT NULL DEFAULT '',
    cor       TEXT NOT NULL DEFAULT ''
);
ALTER TABLE node_routing ADD COLUMN pool TEXT NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN pool TEXT NOT NULL DEFAULT '';
-- AUTOINCREMENT: numero nunca é reutilizado, mesmo após apagar o node.
CREATE TABLE node_numeros (
    numero    INTEGER PRIMARY KEY AUTOINCREMENT,
    node_hash TEXT NOT NULL UNIQUE
);
