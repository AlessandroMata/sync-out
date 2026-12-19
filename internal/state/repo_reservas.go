package state

import (
	"database/sql"
	"errors"
)

// Bloqueio blocks one (node, chave) pair until AteNs. Rows are kept as history
// once released (LiberadoEmNs > 0); active rows have LiberadoEmNs == 0.
type Bloqueio struct {
	ID              int64
	NodeHash        string
	Chave           string
	IP              string // egress medido no momento do bloqueio
	InicioNs        int64
	AteNs           int64
	Motivo          string
	Evidencia       string
	Origem          string // sync-out | central | manual
	LiberadoEmNs    int64
	LiberadoPor     string
	MotivoLiberacao string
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

const bloqueioCols = `id, node_hash, chave, ip, inicio_ns, ate_ns, motivo, evidencia, origem, liberado_em_ns, liberado_por, motivo_liberacao`

// ListBloqueios returns the active (not released) blocks.
func (r *StateRepo) ListBloqueios() ([]Bloqueio, error) {
	rows, err := r.db.Query("SELECT " + bloqueioCols + " FROM bloqueios WHERE liberado_em_ns = 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bloqueio
	for rows.Next() {
		var b Bloqueio
		if err := rows.Scan(&b.ID, &b.NodeHash, &b.Chave, &b.IP, &b.InicioNs, &b.AteNs, &b.Motivo, &b.Evidencia,
			&b.Origem, &b.LiberadoEmNs, &b.LiberadoPor, &b.MotivoLiberacao); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// InsertBloqueio stores a new active block and returns its id.
func (r *StateRepo) InsertBloqueio(b Bloqueio) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO bloqueios (node_hash, chave, ip, inicio_ns, ate_ns, motivo, evidencia, origem)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		b.NodeHash, b.Chave, b.IP, b.InicioNs, b.AteNs, b.Motivo, b.Evidencia, b.Origem)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateBloqueioAte extends/changes the end of an active block (and its text, when given).
func (r *StateRepo) UpdateBloqueioAte(id, ateNs int64, motivo, evidencia string) error {
	_, err := r.db.Exec(`UPDATE bloqueios SET ate_ns = ?, motivo = CASE WHEN ? <> '' THEN ? ELSE motivo END,
		evidencia = CASE WHEN ? <> '' THEN ? ELSE evidencia END WHERE id = ? AND liberado_em_ns = 0`,
		ateNs, motivo, motivo, evidencia, evidencia, id)
	return err
}

// LiberarBloqueio marks an active block as released (history is kept).
func (r *StateRepo) LiberarBloqueio(id, emNs int64, por, motivo string) error {
	_, err := r.db.Exec(`UPDATE bloqueios SET liberado_em_ns = ?, liberado_por = ?, motivo_liberacao = ?
		WHERE id = ? AND liberado_em_ns = 0`, emNs, por, motivo, id)
	return err
}

// CountBloqueiosDesde counts blocks (active or released) of ip on chave started at or after sinceNs.
func (r *StateRepo) CountBloqueiosDesde(ip, chave string, sinceNs int64) (int, error) {
	var n int
	err := r.db.QueryRow("SELECT COUNT(*) FROM bloqueios WHERE ip = ? AND chave = ? AND inicio_ns >= ?", ip, chave, sinceNs).Scan(&n)
	return n, err
}

// PurgeBloqueios removes history released before beforeNs.
func (r *StateRepo) PurgeBloqueios(beforeNs int64) error {
	_, err := r.db.Exec("DELETE FROM bloqueios WHERE liberado_em_ns > 0 AND liberado_em_ns < ?", beforeNs)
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

// Reserva is a persisted reservation (chave, conta); times are unix ns.
type Reserva struct {
	Chave, Conta, NodeHash, SaidaTag, IP string
	CriadaEmNs, ExpiraEmNs               int64
}

// ListReservas returns every stored reservation (caller filters expired ones).
func (r *StateRepo) ListReservas() ([]Reserva, error) {
	rows, err := r.db.Query("SELECT chave, conta, node_hash, saida_tag, ip, criada_em, expira_em FROM reservas")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reserva
	for rows.Next() {
		var x Reserva
		if err := rows.Scan(&x.Chave, &x.Conta, &x.NodeHash, &x.SaidaTag, &x.IP, &x.CriadaEmNs, &x.ExpiraEmNs); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// UpsertReservas stores rs in one transaction.
func (r *StateRepo) UpsertReservas(rs []Reserva) error {
	if len(rs) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, x := range rs {
		if _, err := tx.Exec(`INSERT INTO reservas (chave, conta, node_hash, saida_tag, ip, criada_em, expira_em)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(chave, conta) DO UPDATE SET node_hash = excluded.node_hash, saida_tag = excluded.saida_tag,
			ip = excluded.ip, criada_em = excluded.criada_em, expira_em = excluded.expira_em`,
			x.Chave, x.Conta, x.NodeHash, x.SaidaTag, x.IP, x.CriadaEmNs, x.ExpiraEmNs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteReservas removes the given (chave, conta) pairs in one transaction.
func (r *StateRepo) DeleteReservas(ks [][2]string) error {
	if len(ks) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, k := range ks {
		if _, err := tx.Exec("DELETE FROM reservas WHERE chave = ? AND conta = ?", k[0], k[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}
