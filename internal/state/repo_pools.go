package state

import (
	"database/sql"
	"strings"
)

// Pool is a named group of egress nodes. Nome is the immutable identifier.
type Pool struct {
	ID        int64  `json:"id"`
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Cor       string `json:"cor"`
}

// ListPools returns all pools ordered by name.
func (r *StateRepo) ListPools() ([]Pool, error) {
	rows, err := r.db.Query("SELECT id, nome, descricao, cor FROM pools ORDER BY nome")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pool{}
	for rows.Next() {
		var p Pool
		if err := rows.Scan(&p.ID, &p.Nome, &p.Descricao, &p.Cor); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPool returns one pool by name (ErrNotFound when absent).
func (r *StateRepo) GetPool(nome string) (Pool, error) {
	var p Pool
	err := r.db.QueryRow("SELECT id, nome, descricao, cor FROM pools WHERE nome = ?", nome).
		Scan(&p.ID, &p.Nome, &p.Descricao, &p.Cor)
	if err == sql.ErrNoRows {
		return Pool{}, ErrNotFound
	}
	return p, err
}

// CreatePool inserts a pool (ErrConflict when the name exists).
func (r *StateRepo) CreatePool(p Pool) (Pool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.Exec("INSERT INTO pools (nome, descricao, cor) VALUES (?, ?, ?)", p.Nome, p.Descricao, p.Cor)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Pool{}, ErrConflict
		}
		return Pool{}, err
	}
	p.ID, _ = res.LastInsertId()
	return p, nil
}

// UpdatePool changes descricao/cor of an existing pool.
func (r *StateRepo) UpdatePool(p Pool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.Exec("UPDATE pools SET descricao = ?, cor = ? WHERE nome = ?", p.Descricao, p.Cor, p.Nome)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePool removes the pool and clears every reference to it (nodes and
// subscription defaults) in one transaction.
func (r *StateRepo) DeletePool(nome string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("DELETE FROM pools WHERE nome = ?", nome)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec("UPDATE node_routing SET pool = '' WHERE pool = ?", nome); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE subscriptions SET pool = '' WHERE pool = ?", nome); err != nil {
		return err
	}
	return tx.Commit()
}

// Numero returns the stable number of a node, assigning the next one on first
// sight. Numbers are never reused (AUTOINCREMENT) and survive restarts. Returns
// 0 only when the database fails.
func (r *StateRepo) Numero(hash string) int {
	r.nmu.Lock()
	defer r.nmu.Unlock()
	if n, ok := r.numeros[hash]; ok {
		return n
	}
	var n int
	err := r.db.QueryRow("SELECT numero FROM node_numeros WHERE node_hash = ?", hash).Scan(&n)
	if err == sql.ErrNoRows {
		r.mu.Lock()
		var res sql.Result
		res, err = r.db.Exec("INSERT INTO node_numeros (node_hash) VALUES (?)", hash)
		r.mu.Unlock()
		if err == nil {
			id, _ := res.LastInsertId()
			n = int(id)
		}
	}
	if err != nil || n == 0 {
		return 0
	}
	if r.numeros == nil {
		r.numeros = map[string]int{}
	}
	r.numeros[hash] = n
	return n
}

// MoverNumero makes newHash inherit the number of oldHash (IP swap keeps the
// node's number).
func (r *StateRepo) MoverNumero(oldHash, newHash string) error {
	if n := r.Numero(oldHash); n == 0 {
		return ErrNotFound
	}
	r.nmu.Lock()
	defer r.nmu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM node_numeros WHERE node_hash = ?", newHash); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE node_numeros SET node_hash = ? WHERE node_hash = ?", newHash, oldHash); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	delete(r.numeros, newHash)
	if n, ok := r.numeros[oldHash]; ok {
		r.numeros[newHash] = n
		delete(r.numeros, oldHash)
	}
	return nil
}
