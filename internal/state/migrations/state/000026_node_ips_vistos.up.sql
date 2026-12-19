CREATE TABLE IF NOT EXISTS node_ips_vistos (
    node_hash   TEXT NOT NULL,
    ip          TEXT NOT NULL,
    visto_em_ns INTEGER NOT NULL,
    PRIMARY KEY (node_hash, ip)
);
CREATE INDEX IF NOT EXISTS idx_node_ips_vistos_em ON node_ips_vistos(visto_em_ns);
ALTER TABLE eventos ADD COLUMN conta TEXT NOT NULL DEFAULT '';
