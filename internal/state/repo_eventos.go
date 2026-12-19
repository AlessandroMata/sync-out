package state

// Evento is one row of the rotation/stall event log.
type Evento struct {
	ID         int64  `json:"id"`
	Tipo       string `json:"tipo"`
	Saida      string `json:"saida"`
	Chave      string `json:"chave"`
	Motivo     string `json:"motivo"`
	Conta      string `json:"conta,omitempty"`
	IPAntigo   string `json:"ip_antigo"`
	IPNovo     string `json:"ip_novo"`
	HashAntigo string `json:"hash_antigo"`
	HashNovo   string `json:"hash_novo"`
	QuandoNs   int64  `json:"-"`
}

// InsertEvento appends an event and returns its id.
func (r *StateRepo) InsertEvento(e Evento) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO eventos (tipo, saida, chave, motivo, ip_antigo, ip_novo, hash_antigo, hash_novo, quando_ns, conta)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, e.Tipo, e.Saida, e.Chave, e.Motivo, e.IPAntigo, e.IPNovo, e.HashAntigo, e.HashNovo, e.QuandoNs, e.Conta)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListEventos returns events with id > desde (ascending), optionally filtered
// by tipo and by quando >= aposNs.
func (r *StateRepo) ListEventos(desde int64, limite int, tipo string, aposNs int64) ([]Evento, error) {
	rows, err := r.db.Query(`SELECT id, tipo, saida, chave, motivo, ip_antigo, ip_novo, hash_antigo, hash_novo, quando_ns, conta FROM eventos
		WHERE id > ? AND (? = '' OR tipo = ?) AND quando_ns >= ? ORDER BY id LIMIT ?`,
		desde, tipo, tipo, aposNs, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Evento{}
	for rows.Next() {
		var e Evento
		if err := rows.Scan(&e.ID, &e.Tipo, &e.Saida, &e.Chave, &e.Motivo, &e.IPAntigo, &e.IPNovo, &e.HashAntigo, &e.HashNovo, &e.QuandoNs, &e.Conta); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MigrarNodeHash moves blocks, daily usage and routing preference from one
// node hash to another in a single transaction (node server swap).
func (r *StateRepo) MigrarNodeHash(old, novo string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		"UPDATE OR REPLACE bloqueios SET node_hash = ? WHERE node_hash = ? AND liberado_em_ns = 0",
		"UPDATE OR REPLACE uso_diario SET node_hash = ? WHERE node_hash = ?",
		"UPDATE OR REPLACE node_routing SET node_hash = ? WHERE node_hash = ?",
		"UPDATE OR REPLACE reservas SET node_hash = ? WHERE node_hash = ?",
	} {
		if _, err := tx.Exec(q, novo, old); err != nil {
			return err
		}
	}
	return tx.Commit()
}
