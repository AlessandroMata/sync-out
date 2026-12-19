package reservas

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/nodestats"
	"github.com/Resinat/Resin/internal/state"
)

// Event types.
const (
	EvRotacaoIniciada  = "rotacao_iniciada"
	EvRotacaoConcluida = "rotacao_concluida"
	EvRotacaoFalhou    = "rotacao_falhou"
	EvTribunalParado   = "tribunal_parado"
	EvIPDuplicado      = "ip_duplicado"
	EvReservaRealocada = "reserva_realocada"

	provedorNordVPN = "nordvpn"
	tipoVPN         = "vpn"
)

// Defaults of the automatic rotation caps.
const (
	defaultRotacaoPorNodeMin = 30
	defaultRotacaoPorHora    = 3
	defaultMinTribunais      = 3
)

// Troca is what the backend reports after swapping a NordVPN node's server.
type Troca struct {
	HashAntigo, HashNovo         string
	IPAntigo, IPNovo             string
	ServidorAntigo, ServidorNovo string
}

// TrocaResp is the body of POST /saidas/{saida}/actions/trocar-ip.
type TrocaResp struct {
	Saida          string `json:"saida"`
	IPAntigo       string `json:"ip_antigo"`
	IPNovo         string `json:"ip_novo"`
	ServidorAntigo string `json:"servidor_antigo"`
	ServidorNovo   string `json:"servidor_novo"`
}

// EventoResp is an event as exposed by GET /eventos and the webhook.
type EventoResp struct {
	ID          int64          `json:"id"`
	Tipo        string         `json:"tipo"`
	Saida       string         `json:"saida"` // "<lista>/<tag>"
	SaidaTag    string         `json:"saida_tag"`
	Chave       string         `json:"chave"` // várias chaves separadas por vírgula em bloqueios_em_n_tribunais
	Tribunal    TribunalNome   `json:"tribunal"`
	Tribunais   []TribunalNome `json:"tribunais,omitempty"` // só quando Chave tem várias
	Motivo      string         `json:"motivo"`
	Conta       string         `json:"conta,omitempty"`
	SaidaAntiga string         `json:"saida_antiga,omitempty"` // reserva_realocada: hash
	SaidaNova   string         `json:"saida_nova,omitempty"`
	IPAntigo    string         `json:"ip_antigo"`
	IPNovo      string         `json:"ip_novo"`
	HashAntigo  string         `json:"hash_antigo"`
	HashNovo    string         `json:"hash_novo"`
	Numero      int            `json:"numero"` // 0 = evento sem saída (ou saída removida)
	Quando      string         `json:"quando"`
}

// numeros maps node hash -> numero fixo for the nodes currently in the pool.
func (m *Manager) numeros() map[string]int {
	out := map[string]int{}
	for _, n := range m.be.Nodes() {
		out[n.Hash] = n.Numero
	}
	return out
}

func eventoResp(e state.Evento, numeros map[string]int) EventoResp {
	tag := e.Saida
	if i := strings.LastIndex(tag, "/"); i >= 0 {
		tag = tag[i+1:]
	}
	num := numeros[e.HashNovo]
	if num == 0 {
		num = numeros[e.HashAntigo]
	}
	r := EventoResp{ID: e.ID, Tipo: e.Tipo, Saida: e.Saida, SaidaTag: tag, Chave: e.Chave, Motivo: e.Motivo, IPAntigo: e.IPAntigo,
		IPNovo: e.IPNovo, HashAntigo: e.HashAntigo, HashNovo: e.HashNovo, Numero: num, Quando: time.Unix(0, e.QuandoNs).UTC().Format(time.RFC3339)}
	r.Conta = e.Conta
	if e.Tipo == EvReservaRealocada {
		r.SaidaAntiga, r.SaidaNova = e.HashAntigo, e.HashNovo
	}
	if strings.Contains(e.Chave, ",") {
		for _, c := range strings.Split(e.Chave, ",") {
			r.Tribunais = append(r.Tribunais, NomeTribunal(c))
		}
	} else {
		r.Tribunal = NomeTribunal(e.Chave)
	}
	return r
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}

// rotacaoOptionsFromEnv fills the rotation fields of o from RESIN_ROTACAO_* / RESIN_EVENTOS_WEBHOOK_URL.
func rotacaoOptionsFromEnv(o *Options) {
	v := strings.ToLower(os.Getenv("RESIN_ROTACAO_AUTO"))
	o.RotacaoAuto = v == "" || v == "true" || v == "1"
	o.RotacaoPorNodeMin = envInt("RESIN_ROTACAO_POR_NODE_MIN", defaultRotacaoPorNodeMin)
	o.RotacaoPorHora = envInt("RESIN_ROTACAO_POR_HORA", defaultRotacaoPorHora)
	o.RotacaoMinTribunais = defaultMinTribunais
	if n, err := strconv.Atoi(os.Getenv("RESIN_ROTACAO_MIN_TRIBUNAIS")); err == nil && n >= 0 {
		o.RotacaoMinTribunais = n
	}
	o.WebhookURL = os.Getenv("RESIN_EVENTOS_WEBHOOK_URL")
}

// carregarRotacoes rebuilds the rotation history (for the caps) from the event log.
func (m *Manager) carregarRotacoes() {
	m.rotPorNode = map[string]time.Time{}
	evs, err := m.st.ListEventos(0, 1000, EvRotacaoIniciada, m.now().Add(-time.Hour).UnixNano())
	if err != nil {
		log.Printf("reservas: carregar rotacoes: %v", err)
		return
	}
	for _, e := range evs {
		if e.Motivo == motivoIPUnico { // fluxo ip único não consome os tetos
			continue
		}
		m.marcarRotacao(e.Saida, time.Unix(0, e.QuandoNs))
	}
}

// marcarRotacao records a rotation start. Caller holds trocaMu (or is single-threaded).
func (m *Manager) marcarRotacao(saida string, t time.Time) {
	m.rotPorNode[saida] = t
	m.rotHora = append(m.rotHora, t)
}

// tetoGlobal reports whether the per-hour cap is reached. Caller holds trocaMu.
func (m *Manager) tetoGlobal(now time.Time) bool {
	keep := m.rotHora[:0]
	for _, t := range m.rotHora {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	m.rotHora = keep
	return len(m.rotHora) >= m.opt.RotacaoPorHora
}

// tetoNode reports whether saida was rotated within the per-node window. Caller holds trocaMu.
func (m *Manager) tetoNode(saida string, now time.Time) bool {
	t, ok := m.rotPorNode[saida]
	return ok && now.Sub(t) < time.Duration(m.opt.RotacaoPorNodeMin)*time.Minute
}

// registrar stores an event, then posts it to the webhook (async, 5 s timeout, no retry).
func (m *Manager) registrar(e state.Evento) {
	e.QuandoNs = m.now().UnixNano()
	id, err := m.st.InsertEvento(e)
	if err != nil {
		log.Printf("reservas: gravar evento %s: %v", e.Tipo, err)
	}
	e.ID = id
	if m.opt.WebhookURL == "" {
		return
	}
	body, _ := json.Marshal(eventoResp(e, m.numeros()))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.opt.WebhookURL, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			log.Printf("reservas: webhook evento %s: %v", e.Tipo, err)
			return
		}
		_ = resp.Body.Close()
	}()
}

// Eventos lists events with id > desde (limite default 100, max 1000).
func (m *Manager) Eventos(desde int64, limite int, tipo string) ([]EventoResp, error) {
	if limite <= 0 {
		limite = 100
	}
	limite = min(limite, 1000)
	evs, err := m.st.ListEventos(desde, limite, tipo, 0)
	if err != nil {
		return nil, erro(500, "interno", err.Error())
	}
	out := make([]EventoResp, 0, len(evs))
	nums := m.numeros()
	for _, e := range evs {
		out = append(out, eventoResp(e, nums))
	}
	return out, nil
}

// TrocarIP swaps the NordVPN server of saida (hash or "<lista>/<tag>") and
// migrates leases, reservations, blocks and usage to the new node hash.
func (m *Manager) TrocarIP(saida string) (*TrocaResp, error) {
	n, ok := achar(m.be.Nodes(), saida)
	if !ok {
		return nil, erro(404, "saida_desconhecida", "saída não encontrada: "+saida)
	}
	if n.Provedor != provedorNordVPN {
		return nil, erro(400, "saida_nao_nordvpn", "só saídas de fonte nordvpn trocam de IP")
	}
	m.trocaMu.Lock()
	defer m.trocaMu.Unlock()
	return m.trocarLocked(n, "manual", "")
}

// trocarLocked runs one swap. Caller holds trocaMu and not mu.
func (m *Manager) trocarLocked(n NodeInfo, motivo, chave string) (*TrocaResp, error) {
	if motivo != motivoIPUnico { // o fluxo ip único tem teto próprio
		m.marcarRotacao(n.Tag, m.now())
	}
	m.registrar(state.Evento{Tipo: EvRotacaoIniciada, Saida: n.Tag, Chave: chave, Motivo: motivo, IPAntigo: n.IP, HashAntigo: n.Hash})
	t, err := m.be.TrocarIP(n.Hash)
	if err != nil {
		m.registrar(state.Evento{Tipo: EvRotacaoFalhou, Saida: n.Tag, Chave: chave, Motivo: err.Error(), IPAntigo: n.IP, HashAntigo: n.Hash})
		return nil, erro(502, "troca_falhou", err.Error())
	}
	m.mu.Lock()
	m.migrar(t.HashAntigo, t.HashNovo, t.IPNovo)
	if chave != "" && t.IPNovo != "" && t.IPNovo != t.IPAntigo {
		for _, c := range strings.Split(chave, ",") {
			if b, ok := m.bloq[bkey{t.HashNovo, c}]; ok {
				m.liberarBloqueio(b, m.now(), "sistema", "troca_ip")
			}
		}
	}
	m.mu.Unlock()
	m.registrar(state.Evento{Tipo: EvRotacaoConcluida, Saida: n.Tag, Chave: chave, Motivo: motivo, IPAntigo: t.IPAntigo, IPNovo: t.IPNovo, HashAntigo: t.HashAntigo, HashNovo: t.HashNovo})
	return &TrocaResp{Saida: n.Tag, IPAntigo: t.IPAntigo, IPNovo: t.IPNovo,
		ServidorAntigo: t.ServidorAntigo, ServidorNovo: t.ServidorNovo}, nil
}

// migrar moves in-memory and persisted state from the old node hash to the new one. Caller holds mu.
func (m *Manager) migrar(old, novo, ip string) {
	if old == novo {
		return
	}
	if err := m.st.MigrarNodeHash(old, novo); err != nil {
		log.Printf("reservas: migrar hash %s->%s: %v", old, novo, err)
	}
	nodestats.FalhasGlobal.Migrar(old, novo)
	nodestats.IPsVistosGlobal.Esquecer(old)
	for _, r := range m.res {
		if r.node == old {
			delete(m.ipConta, r.conta) // medição do IP antigo não vale mais
			r.node = novo
			m.suja[rkey{r.chave, r.conta}] = true
			if ip != "" {
				r.ip = ip
			}
		}
	}
	for k, b := range m.bloq {
		if k.node == old {
			delete(m.bloq, k)
			b.NodeHash = novo
			m.bloq[bkey{novo, k.chave}] = b
		}
	}
	for k, n := range m.uso {
		if k.node == old {
			delete(m.uso, k)
			m.uso[bkey{novo, k.chave}] += n
		}
	}
}

// Bloquear blocks (node, chave) and, when that leaves the chave without any
// usable vpn output, rotates the IP of one NordVPN output.
func (m *Manager) Bloquear(p BloqueioPedido) (*BloqueioResp, error) {
	r, err := m.bloquear(p)
	if err == nil {
		verificar := func() {
			m.verificarParada(p.Chave)
			m.verificarMultiTribunais()
		}
		if m.opt.Sincrono {
			verificar()
		} else {
			go verificar()
		}
	}
	return r, err
}

// paradoDedup is the minimum gap between two tribunal_parado events of the same (chave, motivo).
const paradoDedup = 10 * time.Minute

// verificarParada rotates one NordVPN output when every eligible vpn output
// of chave is blocked, within the caps; above them it records tribunal_parado.
// "Blocked longest" is approximated by the earliest block expiry.
func (m *Manager) verificarParada(chave string) {
	if !m.opt.RotacaoAuto || EhTecnica(chave) {
		return
	}
	m.mu.Lock()
	now := m.now()
	ef, ok := m.efetivo(chave)
	if !ok {
		m.mu.Unlock()
		return
	}
	var cands []NodeInfo
	eleg := 0
	nodes := m.be.Nodes()
	m.agrupar(nodes)
	for _, n := range nodes {
		if n.Tipo != tipoVPN || !n.Healthy || !ef.aceita(n.Tipo, n.Pool) || (ef.PrioridadeMax != nil && n.Priority > *ef.PrioridadeMax) {
			continue
		}
		eleg++
		if _, blk := m.bloqueado(n.Hash, chave, now); !blk {
			m.mu.Unlock()
			return
		}
		if n.Provedor == provedorNordVPN {
			cands = append(cands, n)
		}
	}
	if eleg == 0 {
		m.mu.Unlock()
		return
	}
	// bloqueada há mais tempo = menor inicio (fallback: ate, quando inicio vazio)
	desde := func(h string) int64 {
		b, _ := m.blocoDe(h, chave, now)
		if b.InicioNs > 0 {
			return b.InicioNs
		}
		return b.AteNs
	}
	sort.Slice(cands, func(i, j int) bool { return desde(cands[i].Hash) < desde(cands[j].Hash) })
	m.mu.Unlock()

	if !m.trocaMu.TryLock() { // uma troca por vez
		return
	}
	defer m.trocaMu.Unlock()
	parado := func(motivo string) {
		k := chave + "|" + motivo
		if t, ok := m.paradoEm[k]; ok && now.Sub(t) < paradoDedup {
			return
		}
		if m.paradoEm == nil {
			m.paradoEm = map[string]time.Time{}
		}
		m.paradoEm[k] = now
		m.registrar(state.Evento{Tipo: EvTribunalParado, Chave: chave, Motivo: motivo})
	}
	if len(cands) == 0 {
		parado("sem_saida_nordvpn")
		return
	}
	if m.tetoGlobal(now) {
		parado("teto_por_hora")
		return
	}
	for _, n := range cands {
		if !m.tetoNode(n.Tag, now) {
			_, _ = m.trocarLocked(n, "tribunal_sem_saida_vpn", chave)
			return
		}
	}
	parado("teto_por_node")
}

// ipDupDedup is the minimum gap between two ip_duplicado events of the same pair.
const ipDupDedup = time.Hour

// verificarDuplicados records ip_duplicado (once per hour per pair) for healthy
// outputs sharing an egress IP and, with RotacaoAuto, swaps the IP of the
// nordvpn output with the fewest active reservations (within the caps).
func (m *Manager) verificarDuplicados() {
	nodes := m.be.Nodes()
	por := map[string][]NodeInfo{}
	for _, n := range nodes {
		if n.Healthy && ipValido(n.IP) {
			por[n.IP] = append(por[n.IP], n)
		}
	}
	var grupos [][]NodeInfo
	for _, g := range por {
		if len(g) > 1 {
			sort.Slice(g, func(i, j int) bool { return g[i].Tag < g[j].Tag })
			grupos = append(grupos, g)
		}
	}
	if len(grupos) == 0 {
		return
	}
	sort.Slice(grupos, func(i, j int) bool { return grupos[i][0].Tag < grupos[j][0].Tag })
	if !m.trocaMu.TryLock() { // uma troca por vez
		return
	}
	defer m.trocaMu.Unlock()
	now := m.now()
	if m.paradoEm == nil {
		m.paradoEm = map[string]time.Time{}
	}
	m.mu.Lock()
	ativas := map[string]int{}
	for _, r := range m.res {
		ativas[r.node]++
	}
	m.mu.Unlock()
	trocou := false
	for _, g := range grupos {
		for i := range g {
			for j := i + 1; j < len(g); j++ {
				k := "ip_duplicado|" + g[i].Tag + "|" + g[j].Tag
				if t, ok := m.paradoEm[k]; ok && now.Sub(t) < ipDupDedup {
					continue
				}
				m.paradoEm[k] = now
				m.registrar(state.Evento{Tipo: EvIPDuplicado, Saida: g[i].Tag, Motivo: "compartilha IP com " + g[j].Tag, IPAntigo: g[i].IP})
			}
		}
		if !m.opt.RotacaoAuto || trocou || m.tetoGlobal(now) {
			continue
		}
		var cands []NodeInfo
		for _, n := range g {
			if n.Provedor == provedorNordVPN && !m.tetoNode(n.Tag, now) {
				cands = append(cands, n)
			}
		}
		if len(cands) == 0 {
			continue
		}
		sort.SliceStable(cands, func(i, j int) bool { return ativas[cands[i].Hash] < ativas[cands[j].Hash] })
		_, _ = m.trocarLocked(cands[0], "ip_duplicado", "")
		trocou = true // uma troca por verificação
	}
}

// verificarMultiTribunais rotates the IP of a NordVPN output blocked in at
// least RotacaoMinTribunais distinct tribunais (0.00:* ignored), within the same
// caps and mutex as verificarParada. Exceeding a cap just skips (no event).
func (m *Manager) verificarMultiTribunais() {
	if !m.opt.RotacaoAuto || m.opt.RotacaoMinTribunais <= 0 {
		return
	}
	m.mu.Lock()
	now := m.now()
	porNode := map[string][]string{}
	for k := range m.bloq {
		if _, blk := m.bloqueado(k.node, k.chave, now); blk && !EhTecnica(k.chave) {
			porNode[k.node] = append(porNode[k.node], k.chave)
		}
	}
	type cand struct {
		n      NodeInfo
		chaves []string
	}
	var cands []cand
	for _, n := range m.be.Nodes() {
		if cs := porNode[n.Hash]; n.Provedor == provedorNordVPN && n.Healthy && len(cs) >= m.opt.RotacaoMinTribunais {
			sort.Strings(cs)
			cands = append(cands, cand{n, cs})
		}
	}
	m.mu.Unlock()
	if len(cands) == 0 || !m.trocaMu.TryLock() {
		return
	}
	defer m.trocaMu.Unlock()
	sort.SliceStable(cands, func(i, j int) bool { return len(cands[i].chaves) > len(cands[j].chaves) })
	for _, c := range cands {
		if m.tetoGlobal(now) {
			return
		}
		if !m.tetoNode(c.n.Tag, now) {
			_, _ = m.trocarLocked(c.n, "bloqueios_em_n_tribunais", strings.Join(c.chaves, ","))
		}
	}
}
