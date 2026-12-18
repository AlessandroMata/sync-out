package state

import (
	"database/sql"
	"errors"
)

// Bloqueio blocks one (node, chave) pair until AteNs.
type Bloqueio struct {
	NodeHash  string
	Chave     string
	IP        string
	AteNs     int64
	Motivo    string
	Evidencia string
}

// UsoDiario is the number of reservations granted for (node, chave) in a day.
type UsoDiario struct {
	NodeHash string
	Chave    string
	N        int
}

// GetTribunaisConfig returns the stored YAML ("" when none).
func (r *StateRepo) GetTribunaisConfig() (string, error) {
	var y string
	err := r.db.QueryRow("SELECT yaml FROM tribunais_config WHERE id = 1").Scan(&y)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return y, err
}

// SetTribunaisConfig stores the YAML.
func (r *StateRepo) SetTribunaisConfig(y string) error {
	_, err := r.db.Exec(`INSERT INTO tribunais_config (id, yaml) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET yaml = excluded.yaml`, y)
	return err
}

// ListBloqueios returns all persisted blocks.
func (r *StateRepo) ListBloqueios() ([]Bloqueio, error) {
	rows, err := r.db.Query("SELECT node_hash, chave, ip, ate_ns, motivo, evidencia FROM bloqueios")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bloqueio
	for rows.Next() {
		var b Bloqueio
		if err := rows.Scan(&b.NodeHash, &b.Chave, &b.IP, &b.AteNs, &b.Motivo, &b.Evidencia); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// UpsertBloqueio stores (or replaces) a block.
func (r *StateRepo) UpsertBloqueio(b Bloqueio) error {
	_, err := r.db.Exec(`INSERT INTO bloqueios (node_hash, chave, ip, ate_ns, motivo, evidencia)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_hash, chave) DO UPDATE SET ip = excluded.ip, ate_ns = excluded.ate_ns,
		motivo = excluded.motivo, evidencia = excluded.evidencia`,
		b.NodeHash, b.Chave, b.IP, b.AteNs, b.Motivo, b.Evidencia)
	return err
}

// DeleteBloqueio removes a block.
func (r *StateRepo) DeleteBloqueio(nodeHash, chave string) error {
	_, err := r.db.Exec("DELETE FROM bloqueios WHERE node_hash = ? AND chave = ?", nodeHash, chave)
	return err
}

// ListUsoDiario returns usage for one day and drops older days.
func (r *StateRepo) ListUsoDiario(dia string) ([]UsoDiario, error) {
	if _, err := r.db.Exec("DELETE FROM uso_diario WHERE dia < ?", dia); err != nil {
		return nil, err
	}
	rows, err := r.db.Query("SELECT node_hash, chave, n FROM uso_diario WHERE dia = ?", dia)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsoDiario
	for rows.Next() {
		var u UsoDiario
		if err := rows.Scan(&u.NodeHash, &u.Chave, &u.N); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// IncUsoDiario increments the day counter for (node, chave).
func (r *StateRepo) IncUsoDiario(dia, nodeHash, chave string) error {
	_, err := r.db.Exec(`INSERT INTO uso_diario (dia, node_hash, chave, n) VALUES (?, ?, ?, 1)
		ON CONFLICT(dia, node_hash, chave) DO UPDATE SET n = n + 1`, dia, nodeHash, chave)
	return err
}
