ALTER TABLE eventos DROP COLUMN conta;
DROP INDEX IF EXISTS idx_node_ips_vistos_em;
DROP TABLE IF EXISTS node_ips_vistos;
