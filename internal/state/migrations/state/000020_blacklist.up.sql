-- Bloqueios passam a guardar histórico: uma linha por bloqueio, liberada (não apagada) ao vencer.
ALTER TABLE bloqueios RENAME TO bloqueios_old;
CREATE TABLE bloqueios (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    node_hash        TEXT NOT NULL,
    chave            TEXT NOT NULL,
    ip               TEXT NOT NULL DEFAULT '',
    inicio_ns        INTEGER NOT NULL DEFAULT 0,
    ate_ns           INTEGER NOT NULL,
    motivo           TEXT NOT NULL DEFAULT '',
    evidencia        TEXT NOT NULL DEFAULT '',
    origem           TEXT NOT NULL DEFAULT 'central',
    liberado_em_ns   INTEGER NOT NULL DEFAULT 0,
    liberado_por     TEXT NOT NULL DEFAULT '',
    motivo_liberacao TEXT NOT NULL DEFAULT ''
);
INSERT INTO bloqueios (node_hash, chave, ip, inicio_ns, ate_ns, motivo, evidencia)
    SELECT node_hash, chave, ip, 0, ate_ns, motivo, evidencia FROM bloqueios_old;
DROP TABLE bloqueios_old;
CREATE UNIQUE INDEX bloqueios_ativo ON bloqueios (node_hash, chave) WHERE liberado_em_ns = 0;
CREATE INDEX bloqueios_ip_chave ON bloqueios (ip, chave, inicio_ns);
