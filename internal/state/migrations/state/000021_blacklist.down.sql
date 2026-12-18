ALTER TABLE bloqueios RENAME TO bloqueios_new;
CREATE TABLE bloqueios (
    node_hash TEXT NOT NULL,
    chave     TEXT NOT NULL,
    ip        TEXT NOT NULL DEFAULT '',
    ate_ns    INTEGER NOT NULL,
    motivo    TEXT NOT NULL DEFAULT '',
    evidencia TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (node_hash, chave)
);
INSERT INTO bloqueios (node_hash, chave, ip, ate_ns, motivo, evidencia)
    SELECT node_hash, chave, ip, ate_ns, motivo, evidencia FROM bloqueios_new WHERE liberado_em_ns = 0;
DROP TABLE bloqueios_new;
