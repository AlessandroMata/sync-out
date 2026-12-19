package state

// TailscaleChave é o que o painel guarda localmente sobre uma chave do Headscale
// (o Headscale não guarda descrição nem quem criou).
type TailscaleChave struct {
	ID        string
	Descricao string
	CriadoPor string
	CriadoEm  int64
	NomeNode  string // preenchido só pelo instalador "Adicionar node"
	AutoSaida bool   // liga a saída quando a máquina da chave ficar online
}

// TailscaleHistorico é uma ação administrativa registrada.
type TailscaleHistorico struct {
	ID      int64  `json:"id"`
	Quem    string `json:"quem"`
	Quando  int64  `json:"quando"`
	Acao    string `json:"acao"`
	Maquina string `json:"maquina"`
	Motivo  string `json:"motivo"`
}

// SaveTailscaleChave grava (ou substitui) os dados locais de uma chave.
func (r *StateRepo) SaveTailscaleChave(c TailscaleChave) error {
	_, err := r.db.Exec(`INSERT OR REPLACE INTO tailscale_chaves (id, descricao, criado_por, criado_em, nome_node, auto_saida)
		VALUES (?,?,?,?,?,?)`, c.ID, c.Descricao, c.CriadoPor, c.CriadoEm, c.NomeNode, c.AutoSaida)
	return err
}

// ListTailscaleChaves devolve todas as chaves locais por id.
func (r *StateRepo) ListTailscaleChaves() (map[string]TailscaleChave, error) {
	rows, err := r.db.Query(`SELECT id, descricao, criado_por, criado_em, nome_node, auto_saida FROM tailscale_chaves`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TailscaleChave{}
	for rows.Next() {
		var c TailscaleChave
		if err := rows.Scan(&c.ID, &c.Descricao, &c.CriadoPor, &c.CriadoEm, &c.NomeNode, &c.AutoSaida); err != nil {
			return nil, err
		}
		out[c.ID] = c
	}
	return out, rows.Err()
}

// ClearTailscaleAutoSaida marca a saída automática da chave como já feita.
func (r *StateRepo) ClearTailscaleAutoSaida(id string) error {
	_, err := r.db.Exec(`UPDATE tailscale_chaves SET auto_saida = 0 WHERE id = ?`, id)
	return err
}

// AddTailscaleHistorico registra uma ação.
func (r *StateRepo) AddTailscaleHistorico(h TailscaleHistorico) error {
	_, err := r.db.Exec(`INSERT INTO tailscale_historico (quem, quando, acao, maquina, motivo) VALUES (?,?,?,?,?)`,
		h.Quem, h.Quando, h.Acao, h.Maquina, h.Motivo)
	return err
}

// ListTailscaleHistorico devolve as ações mais recentes primeiro.
func (r *StateRepo) ListTailscaleHistorico(limite int) ([]TailscaleHistorico, error) {
	rows, err := r.db.Query(`SELECT id, quem, quando, acao, maquina, motivo FROM tailscale_historico ORDER BY id DESC LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TailscaleHistorico{}
	for rows.Next() {
		var h TailscaleHistorico
		if err := rows.Scan(&h.ID, &h.Quem, &h.Quando, &h.Acao, &h.Maquina, &h.Motivo); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
