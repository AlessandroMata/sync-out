package state

import "github.com/Resinat/Resin/internal/nodestats"

// SaveIPsVistos apaga os hashes antigos (troca de IP), grava os IPs sujos e
// remove o que passou da retenção, numa só transação.
func (r *StateRepo) SaveIPsVistos(up []nodestats.IPVisto, apagar []string, minNs int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, h := range apagar {
		if _, err := tx.Exec("DELETE FROM node_ips_vistos WHERE node_hash = ?", h); err != nil {
			return err
		}
	}
	for _, b := range up {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO node_ips_vistos (node_hash, ip, visto_em_ns) VALUES (?,?,?)`,
			b.NodeHash, b.IP, b.VistoEm); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM node_ips_vistos WHERE visto_em_ns < ?", minNs); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadIPsVistos lê os IPs vistos com visto_em >= minNs.
func (r *StateRepo) LoadIPsVistos(minNs int64) ([]nodestats.IPVisto, error) {
	rows, err := r.db.Query(`SELECT node_hash, ip, visto_em_ns FROM node_ips_vistos WHERE visto_em_ns >= ?`, minNs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []nodestats.IPVisto
	for rows.Next() {
		var b nodestats.IPVisto
		if err := rows.Scan(&b.NodeHash, &b.IP, &b.VistoEm); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
