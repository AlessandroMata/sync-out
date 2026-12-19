package state

import "github.com/Resinat/Resin/internal/nodestats"

// SaveNodeFalhas apaga os hashes antigos (troca de IP), grava os baldes sujos
// e remove o que passou da retenção, numa só transação.
func (r *StateRepo) SaveNodeFalhas(up []nodestats.Hora, apagar []string, horaMin int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, h := range apagar {
		if _, err := tx.Exec("DELETE FROM node_falhas_hora WHERE node_hash = ?", h); err != nil {
			return err
		}
	}
	for _, b := range up {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO node_falhas_hora
			(node_hash, hora, sucessos, falhas, falhas_probe, ultimo_erro, ultima_falha_em) VALUES (?,?,?,?,?,?,?)`,
			b.NodeHash, b.Hora, b.Sucessos, b.Falhas, b.FalhasProbe, b.UltimoErro, b.UltimaFalhaEm); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM node_falhas_hora WHERE hora < ?", horaMin); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadNodeFalhas lê os baldes com hora >= horaMin.
func (r *StateRepo) LoadNodeFalhas(horaMin int64) ([]nodestats.Hora, error) {
	rows, err := r.db.Query(`SELECT node_hash, hora, sucessos, falhas, falhas_probe, ultimo_erro, ultima_falha_em
		FROM node_falhas_hora WHERE hora >= ?`, horaMin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []nodestats.Hora
	for rows.Next() {
		var b nodestats.Hora
		if err := rows.Scan(&b.NodeHash, &b.Hora, &b.Sucessos, &b.Falhas, &b.FalhasProbe, &b.UltimoErro, &b.UltimaFalhaEm); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
