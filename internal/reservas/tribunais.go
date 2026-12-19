package reservas

import (
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/state"
	"gopkg.in/yaml.v3"
)

// History origins.
const (
	OrigemManual = "manual"
	OrigemDeploy = "deploy"
	OrigemRegra  = "regra"

	retencaoEstatisticas = 30 * 24 * time.Hour
)

// Patch is the partial update of one chave (PATCH) or the fields of a new one
// (POST, with Chave). Nil fields are left untouched.
type Patch struct {
	Chave           string    `json:"chave,omitempty"`
	Rotulo          *string   `json:"rotulo"`
	Hosts           *[]string `json:"hosts"`
	VagasPorIP      *int      `json:"vagas_por_ip"`
	TetoDiarioPorIP *int      `json:"teto_diario_por_ip"`
	DescansoMinutos *int      `json:"descanso_minutos"`
	IntervaloS      *float64  `json:"intervalo_s"`
	TiposAceitos    *[]string `json:"tipos_aceitos"`
	PoolsAceitos    *[]string `json:"pools_aceitos"`
	Ativo           *bool     `json:"ativo"`
	Motivo          string    `json:"motivo"`
	Autor           string    `json:"autor"`
	Origem          string    `json:"origem"`
}

func (p Patch) aplicar(t *Tribunal) {
	if p.Rotulo != nil {
		t.Rotulo = *p.Rotulo
	}
	if p.Hosts != nil {
		t.Hosts = slices.Clone(*p.Hosts)
	}
	if p.VagasPorIP != nil {
		t.VagasPorIP = p.VagasPorIP
	}
	if p.TetoDiarioPorIP != nil {
		t.TetoDiarioPorIP = p.TetoDiarioPorIP
	}
	if p.DescansoMinutos != nil {
		t.DescansoMinutos = p.DescansoMinutos
	}
	if p.IntervaloS != nil {
		t.IntervaloS = p.IntervaloS
	}
	if p.TiposAceitos != nil {
		t.TiposAceitos = slices.Clone(*p.TiposAceitos)
	}
	if p.PoolsAceitos != nil {
		t.PoolsAceitos = slices.Clone(*p.PoolsAceitos)
	}
	if p.Ativo != nil {
		t.Ativo = p.Ativo
	}
}

// identificar validates motivo/origem and resolves autor+origem. token is
// "admin" or "deploy" (who authenticated).
func identificar(motivo, autor, origem, token string) (string, string, *Erro) {
	if strings.TrimSpace(motivo) == "" {
		return "", "", erro(400, "motivo_obrigatorio", "motivo é obrigatório")
	}
	switch origem {
	case "":
		origem = OrigemManual
	case OrigemRegra:
		if token != "deploy" {
			return "", "", erro(403, "origem_regra_so_deploy", "origem=regra só com o token deploy")
		}
	default:
		return "", "", erro(400, "invalido", "origem inválida (use regra ou omita)")
	}
	if autor == "" {
		autor = token
	}
	return autor, origem, nil
}

func ftoa(p *float64) string {
	if p == nil {
		return ""
	}
	return fmtF(*p)
}

func fmtF(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func itoa(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

// campos lists the audited fields of t (all empty when t is nil).
func campos(t *Tribunal) [][2]string {
	ativo, prio := "", ""
	if t == nil {
		t = &Tribunal{}
	} else {
		ativo = strconv.FormatBool(t.Ativo == nil || *t.Ativo)
		if t.Saidas != nil {
			prio = itoa(t.Saidas.PrioridadeMax)
		}
	}
	return [][2]string{
		{"rotulo", t.Rotulo}, {"hosts", strings.Join(t.Hosts, ",")},
		{"vagas_por_ip", itoa(t.VagasPorIP)}, {"teto_diario_por_ip", itoa(t.TetoDiarioPorIP)},
		{"descanso_minutos", itoa(t.DescansoMinutos)}, {"intervalo_s", ftoa(t.IntervaloS)},
		{"tipos_aceitos", strings.Join(t.TiposAceitos, ",")}, {"pools_aceitos", strings.Join(t.PoolsAceitos, ",")}, {"ativo", ativo}, {"prioridade_max", prio},
	}
}

func difCampos(chave string, o, n *Tribunal) []state.Historico {
	var out []state.Historico
	oc, nc := campos(o), campos(n)
	for i := range oc {
		if oc[i][1] != nc[i][1] {
			out = append(out, state.Historico{Chave: chave, Campo: oc[i][0], Antes: oc[i][1], Depois: nc[i][1]})
		}
	}
	return out
}

// historicoConfig lists every field change between two configs.
func historicoConfig(old, next Config) []state.Historico {
	var out []state.Historico
	ol, nl := old.Padrao, next.Padrao
	for _, f := range []struct {
		nome string
		o, n float64
	}{{"vagas_por_ip", float64(ol.VagasPorIP), float64(nl.VagasPorIP)}, {"teto_diario_por_ip", float64(ol.TetoDiarioPorIP), float64(nl.TetoDiarioPorIP)},
		{"descanso_minutos", float64(ol.DescansoMinutos), float64(nl.DescansoMinutos)}, {"intervalo_s", ol.IntervaloS, nl.IntervaloS}} {
		if f.o != f.n {
			out = append(out, state.Historico{Chave: "padrao", Campo: f.nome, Antes: fmtF(f.o), Depois: fmtF(f.n)})
		}
	}
	om, nm := map[string]*Tribunal{}, map[string]*Tribunal{}
	var chaves []string
	for i := range old.Tribunais {
		om[old.Tribunais[i].Chave] = &old.Tribunais[i]
		chaves = append(chaves, old.Tribunais[i].Chave)
	}
	for i := range next.Tribunais {
		nm[next.Tribunais[i].Chave] = &next.Tribunais[i]
		if om[next.Tribunais[i].Chave] == nil {
			chaves = append(chaves, next.Tribunais[i].Chave)
		}
	}
	sort.Strings(chaves)
	for _, c := range chaves {
		o, n := om[c], nm[c]
		switch {
		case o == nil:
			out = append(out, state.Historico{Chave: c, Campo: "chave", Depois: "criada"})
		case n == nil:
			out = append(out, state.Historico{Chave: c, Campo: "chave", Antes: "existia", Depois: "removida"})
		}
		out = append(out, difCampos(c, o, n)...)
	}
	return out
}

func carimbar(rows []state.Historico, motivo, autor, origem string, quando time.Time) []state.Historico {
	for i := range rows {
		rows[i].Motivo, rows[i].Autor, rows[i].Origem, rows[i].Quando = motivo, autor, origem, quando.Unix()
	}
	return rows
}

// copiaConfig returns a config safe to mutate (Tribunais cloned, Motivo dropped).
// Caller holds mu.
func (m *Manager) copiaConfig() Config {
	c := m.cfg
	c.Tribunais = slices.Clone(m.cfg.Tribunais)
	c.Motivo = ""
	return c
}

// efetivar validates next, persists yml (marshalled when empty) with the
// history rows and activates it. Caller holds mu.
func (m *Manager) efetivar(next Config, yml string, rows []state.Historico) error {
	if err := next.validate(); err != nil {
		return erro(400, "config_invalida", err.Error())
	}
	if err := m.poolsExistem(next); err != nil {
		return erro(400, "config_invalida", err.Error())
	}
	if yml == "" {
		next.Motivo = ""
		b, err := yaml.Marshal(next)
		if err != nil {
			return erro(500, "interno", err.Error())
		}
		yml = string(b)
	}
	if err := m.st.SetTribunaisConfigHist(yml, rows); err != nil {
		return erro(500, "interno", err.Error())
	}
	m.cfg, m.yml = next, yml
	return nil
}

func indice(c Config, chave string) int {
	return slices.IndexFunc(c.Tribunais, func(t Tribunal) bool { return t.Chave == chave })
}

// Atualizar applies a PATCH to one chave. token is "admin" or "deploy".
func (m *Manager) Atualizar(chave string, p Patch, token string) (*Tribunal, error) {
	autor, origem, e := identificar(p.Motivo, p.Autor, p.Origem, token)
	if e != nil {
		return nil, e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copiaConfig()
	i := indice(next, chave)
	if i < 0 {
		return nil, erro(404, "chave_desconhecida", "chave não configurada: "+chave)
	}
	old := next.Tribunais[i]
	p.aplicar(&next.Tribunais[i])
	rows := carimbar(difCampos(chave, &old, &next.Tribunais[i]), p.Motivo, autor, origem, m.now())
	if err := m.efetivar(next, "", rows); err != nil {
		return nil, err
	}
	t := next.Tribunais[i]
	return &t, nil
}

// Criar adds a new chave (POST).
func (m *Manager) Criar(p Patch, token string) (*Tribunal, error) {
	autor, origem, e := identificar(p.Motivo, p.Autor, p.Origem, token)
	if e != nil {
		return nil, e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copiaConfig()
	if indice(next, p.Chave) >= 0 {
		return nil, erro(409, "chave_existente", "chave já configurada: "+p.Chave)
	}
	t := Tribunal{Chave: p.Chave}
	p.aplicar(&t)
	next.Tribunais = append(next.Tribunais, t)
	rows := carimbar(append([]state.Historico{{Chave: p.Chave, Campo: "chave", Depois: "criada"}},
		difCampos(p.Chave, nil, &t)...), p.Motivo, autor, origem, m.now())
	if err := m.efetivar(next, "", rows); err != nil {
		return nil, err
	}
	return &t, nil
}

// Remover deletes a chave (DELETE ?motivo=).
func (m *Manager) Remover(chave, motivo, autor, token string) error {
	autor, origem, e := identificar(motivo, autor, "", token)
	if e != nil {
		return e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copiaConfig()
	i := indice(next, chave)
	if i < 0 {
		return erro(404, "chave_desconhecida", "chave não configurada: "+chave)
	}
	old := next.Tribunais[i]
	next.Tribunais = slices.Delete(next.Tribunais, i, i+1)
	rows := carimbar(append([]state.Historico{{Chave: chave, Campo: "chave", Antes: "existia", Depois: "removida"}},
		difCampos(chave, &old, nil)...), motivo, autor, origem, m.now())
	return m.efetivar(next, "", rows)
}

// Historico lists the newest changes of a chave (default 100, max 1000).
func (m *Manager) Historico(chave string, limite int) ([]state.Historico, error) {
	if limite <= 0 {
		limite = 100
	}
	limite = min(limite, 1000)
	return m.st.ListHistorico(chave, limite)
}

// --- hourly statistics ---

type estKey struct {
	chave string
	hora  int64
}

type estAcc struct {
	reservas, bloqueios, conexoes int
	recusas                       map[string]int
}

// contar bumps a counter of the current hour. Caller holds mu (reads m.now).
func (m *Manager) contar(chave string, f func(*estAcc)) {
	k := estKey{chave, m.now().Unix() / 3600 * 3600}
	m.emu.Lock()
	defer m.emu.Unlock()
	a := m.est[k]
	if a == nil {
		a = &estAcc{recusas: map[string]int{}}
		m.est[k] = a
	}
	f(a)
}

// RegistrarConexao counts one proxy connection of the "publica" platform
// against the chave of the account's active reservation.
func (m *Manager) RegistrarConexao(conta string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var last *reserva
	for _, r := range m.res {
		if r.conta == conta && r.expira.After(now) && (last == nil || r.expira.After(last.expira)) {
			last = r
		}
	}
	if last != nil {
		m.contar(last.chave, func(a *estAcc) { a.conexoes++ })
	}
}

// FlushEstatisticas writes the in-memory counters to the store (and applies the
// 30-day retention). On failure the counters are kept for the next flush.
func (m *Manager) FlushEstatisticas() error {
	m.mu.Lock()
	now := m.now()
	m.mu.Unlock()
	m.emu.Lock()
	cur := m.est
	m.est = map[estKey]*estAcc{}
	m.emu.Unlock()
	if len(cur) == 0 {
		return nil
	}
	rows := make([]state.EstatHora, 0, len(cur))
	for k, a := range cur {
		rows = append(rows, state.EstatHora{Chave: k.chave, Hora: k.hora, Reservas: a.reservas,
			Recusas: a.recusas, Bloqueios: a.bloqueios, Conexoes: a.conexoes})
	}
	if err := m.st.AddEstatisticas(rows, now.Add(-retencaoEstatisticas).Unix()); err != nil {
		m.emu.Lock()
		for k, a := range cur {
			b := m.est[k]
			if b == nil {
				m.est[k] = a
				continue
			}
			b.reservas += a.reservas
			b.bloqueios += a.bloqueios
			b.conexoes += a.conexoes
			for c, n := range a.recusas {
				b.recusas[c] += n
			}
		}
		m.emu.Unlock()
		return err
	}
	return nil
}

// EstatPonto is one hour of counters.
type EstatPonto struct {
	Hora      string         `json:"hora"`
	Reservas  int            `json:"reservas"`
	Recusas   map[string]int `json:"recusas"`
	Bloqueios int            `json:"bloqueios"`
	Conexoes  int            `json:"conexoes"`
}

// EstatTotais sums a window.
type EstatTotais struct {
	Reservas     int            `json:"reservas"`
	Recusas      map[string]int `json:"recusas"`
	RecusasTotal int            `json:"recusas_total"`
	Bloqueios    int            `json:"bloqueios"`
	Conexoes     int            `json:"conexoes"`
}

// EstatResp is the GET /tribunais/{chave}/estatisticas body: one point per hour.
type EstatResp struct {
	Chave    string       `json:"chave"`
	Tribunal TribunalNome `json:"tribunal"`
	Rotulo   string       `json:"rotulo,omitempty"` // só para a fixação de ponte
	Tecnica  bool         `json:"tecnica,omitempty"`
	Janela   string       `json:"janela"`
	Serie    []EstatPonto `json:"serie"`
	Totais   EstatTotais  `json:"totais"`
}

// Estatisticas returns the hourly series of chave for janela "24h" (default) or "7d".
func (m *Manager) Estatisticas(chave, janela string) (*EstatResp, error) {
	horas := 0
	switch janela {
	case "", "24h":
		janela, horas = "24h", 24
	case "7d":
		horas = 7 * 24
	default:
		return nil, erro(400, "invalido", "janela deve ser 24h ou 7d")
	}
	if err := m.FlushEstatisticas(); err != nil {
		log.Printf("reservas: flush estatisticas: %v", err)
	}
	m.mu.Lock()
	now := m.now()
	m.mu.Unlock()
	fim := now.Unix() / 3600 * 3600
	ini := fim - int64(horas-1)*3600
	rows, err := m.st.ListEstatisticas(chave, ini)
	if err != nil {
		return nil, erro(500, "interno", err.Error())
	}
	por := map[int64]state.EstatHora{}
	for _, r := range rows {
		por[r.Hora] = r
	}
	resp := &EstatResp{Chave: chave, Tribunal: NomeTribunal(chave), Janela: janela, Tecnica: EhTecnica(chave), Serie: make([]EstatPonto, 0, horas),
		Totais: EstatTotais{Recusas: map[string]int{}}}
	for h := ini; h <= fim; h += 3600 {
		r := por[h]
		pt := EstatPonto{Hora: time.Unix(h, 0).UTC().Format(time.RFC3339), Reservas: r.Reservas,
			Recusas: map[string]int{}, Bloqueios: r.Bloqueios, Conexoes: r.Conexoes}
		for c, n := range r.Recusas {
			pt.Recusas[c] = n
			resp.Totais.Recusas[c] += n
			resp.Totais.RecusasTotal += n
		}
		resp.Totais.Reservas += r.Reservas
		resp.Totais.Bloqueios += r.Bloqueios
		resp.Totais.Conexoes += r.Conexoes
		resp.Serie = append(resp.Serie, pt)
	}
	if resp.Tecnica {
		resp.Rotulo = RotuloPonte
	}
	return resp, nil
}
