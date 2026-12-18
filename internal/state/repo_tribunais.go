package state

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Historico is one audited change of a tribunal field (Quando = unix seconds).
type Historico struct {
	ID     int64  `json:"id"`
	Chave  string `json:"chave"`
	Campo  string `json:"campo"`
	Antes  string `json:"antes"`
	Depois string `json:"depois"`
	Motivo string `json:"motivo"`
	Autor  string `json:"autor"`
	Origem string `json:"origem"`
	Quando int64  `json:"quando"`
}

// EstatHora holds the counters of one (chave, hour); Hora = unix seconds at the hour start.
type EstatHora struct {
	Chave     string         `json:"chave"`
	Hora      int64          `json:"hora"`
	Reservas  int            `json:"reservas"`
	Recusas   map[string]int `json:"recusas"`
	Bloqueios int            `json:"bloqueios"`
	Conexoes  int            `json:"conexoes"`
}

// SetTribunaisConfigHist stores the YAML and its history rows atomically.
func (r *StateRepo) SetTribunaisConfigHist(y string, h []Historico) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO tribunais_config (id, yaml) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET yaml = excluded.yaml`, y); err != nil {
		return err
	}
	for _, x := range h {
		if _, err := tx.Exec(`INSERT INTO tribunais_historico (chave, campo, antes, depois, motivo, autor, origem, quando)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, x.Chave, x.Campo, x.Antes, x.Depois, x.Motivo, x.Autor, x.Origem, x.Quando); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListHistorico returns the newest rows of a chave first.
func (r *StateRepo) ListHistorico(chave string, limite int) ([]Historico, error) {
	rows, err := r.db.Query(`SELECT id, chave, campo, antes, depois, motivo, autor, origem, quando
		FROM tribunais_historico WHERE chave = ? ORDER BY id DESC LIMIT ?`, chave, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Historico{}
	for rows.Next() {
		var x Historico
		if err := rows.Scan(&x.ID, &x.Chave, &x.Campo, &x.Antes, &x.Depois, &x.Motivo, &x.Autor, &x.Origem, &x.Quando); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// AddEstatisticas adds the deltas to the hourly counters and drops hours before retencaoAntes.
func (r *StateRepo) AddEstatisticas(deltas []EstatHora, retencaoAntes int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range deltas {
		cur := map[string]int{}
		var js string
		err := tx.QueryRow("SELECT recusas FROM tribunais_estatistica_hora WHERE chave = ? AND hora = ?", d.Chave, d.Hora).Scan(&js)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_ = json.Unmarshal([]byte(js), &cur)
		for k, v := range d.Recusas {
			cur[k] += v
		}
		b, _ := json.Marshal(cur)
		if _, err := tx.Exec(`INSERT INTO tribunais_estatistica_hora (chave, hora, reservas, recusas, bloqueios, conexoes)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(chave, hora) DO UPDATE SET reservas = reservas + excluded.reservas, recusas = excluded.recusas,
			bloqueios = bloqueios + excluded.bloqueios, conexoes = conexoes + excluded.conexoes`,
			d.Chave, d.Hora, d.Reservas, string(b), d.Bloqueios, d.Conexoes); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM tribunais_estatistica_hora WHERE hora < ?", retencaoAntes); err != nil {
		return err
	}
	return tx.Commit()
}

// ListEstatisticas returns the hourly rows of a chave with hora >= desde.
func (r *StateRepo) ListEstatisticas(chave string, desde int64) ([]EstatHora, error) {
	rows, err := r.db.Query(`SELECT hora, reservas, recusas, bloqueios, conexoes FROM tribunais_estatistica_hora
		WHERE chave = ? AND hora >= ? ORDER BY hora`, chave, desde)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EstatHora{}
	for rows.Next() {
		e := EstatHora{Chave: chave, Recusas: map[string]int{}}
		var js string
		if err := rows.Scan(&e.Hora, &e.Reservas, &js, &e.Bloqueios, &e.Conexoes); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(js), &e.Recusas)
		out = append(out, e)
	}
	return out, rows.Err()
}
