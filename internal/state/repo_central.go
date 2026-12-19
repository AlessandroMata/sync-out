package state

import (
	"database/sql"
	"errors"
)

// Central is the last snapshot of the Sync central tribunais config
// (RecebidoEm = unix seconds of the last successful read).
type Central struct {
	Versao     string
	RecebidoEm int64
	JSON       string
	UltimoErro string
}

// GetCentral returns the stored snapshot (zero value when none).
func (r *StateRepo) GetCentral() (Central, error) {
	var c Central
	err := r.db.QueryRow("SELECT versao, recebido_em, json, ultimo_erro FROM central_tribunais WHERE id = 1").
		Scan(&c.Versao, &c.RecebidoEm, &c.JSON, &c.UltimoErro)
	if errors.Is(err, sql.ErrNoRows) {
		return Central{}, nil
	}
	return c, err
}

// SetCentral replaces the stored snapshot.
func (r *StateRepo) SetCentral(c Central) error {
	_, err := r.db.Exec(`INSERT INTO central_tribunais (id, versao, recebido_em, json, ultimo_erro) VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET versao = excluded.versao, recebido_em = excluded.recebido_em,
		json = excluded.json, ultimo_erro = excluded.ultimo_erro`, c.Versao, c.RecebidoEm, c.JSON, c.UltimoErro)
	return err
}
