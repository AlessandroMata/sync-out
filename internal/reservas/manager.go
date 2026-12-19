package reservas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Resinat/Resin/internal/nodestats"
	"github.com/Resinat/Resin/internal/state"
	"gopkg.in/yaml.v3"
)

// NodeInfo is a node as seen by the reservation engine.
type NodeInfo struct {
	Hash               string
	Tag                string
	IP                 string
	FalhasConsecutivas int
	Healthy            bool // outbound ready, circuit closed, egress IP known, enabled
	Priority           int
	Weight             int
	Tipo               string
	Pool               string    // "" = sem pool
	Numero             int       // número fixo da saída
	Provedor           string    // provedor da subscription (campo) ou source_type
	Desde              time.Time // circuito aberto desde (zero = sem dado)
}

// Backend is the node pool / router side.
type Backend interface {
	Nodes() []NodeInfo
	// SetLease forces the sticky lease of the "publica" platform for conta.
	SetLease(conta, nodeHash, ip string, expira time.Time) error
	DelLease(conta string)
	// LeaseNode is the node hash the "publica" lease of conta points at now.
	LeaseNode(conta string) (string, bool)
	// TrocarIP swaps the server of a NordVPN node keeping its tag, brings the
	// tunnel up, measures the new egress IP and moves leases and routing
	// preferences to the new node hash. The old node stays up on error.
	TrocarIP(nodeHash string) (Troca, error)
}

// Store is the persistence side (satisfied by *state.StateEngine).
type Store interface {
	GetTribunaisConfig() (string, error)
	SetTribunaisConfig(string) error
	SetTribunaisConfigHist(yml string, h []state.Historico) error
	ListHistorico(chave string, limite int) ([]state.Historico, error)
	AddEstatisticas(deltas []state.EstatHora, retencaoAntes int64) error
	ListEstatisticas(chave string, desde int64) ([]state.EstatHora, error)
	ListBloqueios() ([]state.Bloqueio, error)
	InsertBloqueio(state.Bloqueio) (int64, error)
	UpdateBloqueioAte(id, ateNs int64, motivo, evidencia string) error
	LiberarBloqueio(id, emNs int64, por, motivo string) error
	CountBloqueiosDesde(ip, chave string, sinceNs int64) (int, error)
	PurgeBloqueios(beforeNs int64) error
	ListUsoDiario(dia string) ([]state.UsoDiario, error)
	IncUsoDiario(dia, nodeHash, chave string) error
	InsertEvento(state.Evento) (int64, error)
	ListEventos(desde int64, limite int, tipo string, aposNs int64) ([]state.Evento, error)
	MigrarNodeHash(old, novo string) error
	ListReservas() ([]state.Reserva, error)
	UpsertReservas([]state.Reserva) error
	DeleteReservas([][2]string) error
}

// Options are the response-only settings.
type Options struct {
	ProxyURL string           // SYNC_OUT_PROXY_URL_INTERNO
	Maquina  string           // SYNC_OUT_MAQUINA
	Now      func() time.Time // relógio (testes); nil = time.Now

	// IP rotation (RESIN_ROTACAO_*, RESIN_EVENTOS_WEBHOOK_URL).
	RotacaoAuto       bool   // trocar IP automaticamente quando o tribunal fica sem saída vpn
	RotacaoPorNodeMin int    // no máx. 1 troca por node a cada N min (default 30)
	RotacaoPorHora    int    // no máx. N trocas por hora no total (default 3)
	WebhookURL        string // recebe POST JSON de cada evento
	Sincrono          bool   // verifica parada no mesmo goroutine do POST /bloqueios (testes)
	// Troca por bloqueio em N tribunais distintos (RESIN_ROTACAO_MIN_TRIBUNAIS; 0 desliga).
	RotacaoMinTribunais int

	// IP único (RESIN_IPUNICO_INTERVALO, RESIN_IPUNICO_MAX_TENTATIVAS, RESIN_IPS_PROIBIDOS).
	IPUnicoIntervalo     time.Duration // medição pela conta; default 2m
	IPUnicoMaxTentativas int           // trocas seguidas por saída antes de ip_unico_falhou; default 6
	IPUnicoEspera        time.Duration // espaço entre as 2 medições após cada troca; default 15s
	IPsProibidos         []string
	MedirProxy           string // proxy local da medição (http://127.0.0.1:<porta>); vazio = não mede
	MedirToken           string // RESIN_PROXY_TOKEN (senha do usuário publica.<conta>)
	MedirURL             string // default https://cloudflare.com/cdn-cgi/trace
	// Medir substitui a medição por proxy (testes).
	Medir func(ctx context.Context, conta string) (string, error)

	// Sync central (SYNC_URL_CENTRAL, SYNC_TOKEN_SYNC_OUT, SYNC_CENTRAL_INTERVALO).
	CentralURL       string // vazio = poller desligado
	CentralToken     string
	CentralIntervalo time.Duration // default 5m
}

// OptionsFromEnv reads SYNC_OUT_PROXY_URL_INTERNO / SYNC_OUT_MAQUINA.
func OptionsFromEnv() Options {
	o := Options{ProxyURL: os.Getenv("SYNC_OUT_PROXY_URL_INTERNO"), Maquina: os.Getenv("SYNC_OUT_MAQUINA")}
	rotacaoOptionsFromEnv(&o)
	ipUnicoOptionsFromEnv(&o)
	o.CentralURL, o.CentralToken = os.Getenv("SYNC_URL_CENTRAL"), os.Getenv("SYNC_TOKEN_SYNC_OUT")
	if d, err := time.ParseDuration(os.Getenv("SYNC_CENTRAL_INTERVALO")); err == nil && d > 0 {
		o.CentralIntervalo = d
	}
	if o.ProxyURL == "" {
		o.ProxyURL = "http://sync-out:2260"
	}
	if o.Maquina == "" {
		o.Maquina, _ = os.Hostname()
	}
	return o
}

// Erro is a business/validation error with its HTTP status.
type Erro struct {
	Status        int     `json:"-"`
	Codigo        string  `json:"codigo"`
	Mensagem      string  `json:"mensagem,omitempty"`
	ProximaVagaEm *string `json:"proxima_vaga_em,omitempty"`
	Campo         string  `json:"campo,omitempty"`
}

func (e *Erro) Error() string { return e.Codigo + ": " + e.Mensagem }

func erro(status int, cod, msg string) *Erro {
	return &Erro{Status: status, Codigo: cod, Mensagem: msg}
}

// Pedido is a reservation request.
type Pedido struct {
	Chave       string `json:"chave"`
	Conta       string `json:"conta"`
	TTLSegundos int    `json:"ttl_segundos"`
	MesmaSaida  bool   `json:"mesma_saida"`
	// TiposAceitos só existe para ser recusado: a fonte única é a config.
	TiposAceitos json.RawMessage `json:"tipos_aceitos,omitempty"`
}

// Recusado devolve o erro 400 campo_nao_aceito quando o pedido traz tipos_aceitos.
func (p Pedido) Recusado() *Erro {
	if len(p.TiposAceitos) == 0 {
		return nil
	}
	e := erro(400, "campo_nao_aceito", "tipos_aceitos vem só da config (PUT /tribunais/config)")
	e.Campo = "tipos_aceitos"
	return e
}

// Reserva is the 201 body.
type Reserva struct {
	Chave      string  `json:"chave"`
	Conta      string  `json:"conta"`
	Saida      string  `json:"saida"`
	SaidaTag   string  `json:"saida_tag"`
	Numero     int     `json:"numero"`
	IP         string  `json:"ip"`
	ExpiraEm   string  `json:"expira_em"`
	ProxyURL   string  `json:"proxy_url"`
	Maquina    string  `json:"maquina"`
	VagasPorIP int     `json:"vagas_por_ip"`
	IntervaloS float64 `json:"intervalo_s"`
	Tipo       string  `json:"tipo"`
}

type rkey struct{ chave, conta string }
type bkey struct{ node, chave string }

type reserva struct {
	chave, conta, node, tag, ip, tipo string
	numero                            int
	expira                            time.Time
	criada                            time.Time
	semVaga                           bool // node caiu e não há outro com vaga: a lease ficou onde o roteador pôs
}

// Manager holds reservations (memory), blocks and daily usage (persisted).
type Manager struct {
	mu   sync.Mutex
	be   Backend
	st   Store
	opt  Options
	now  func() time.Time
	loc  *time.Location
	cfg  Config
	yml  string
	res  map[rkey]*reserva
	suja map[rkey]bool // renovadas/alteradas, ainda não gravadas (flush a cada 30 s)
	bloq map[bkey]state.Bloqueio
	grp  map[string][]string // hash -> hashes de todas as saídas com o mesmo IP de egress (só grupos > 1); guarda mu
	uso  map[bkey]int
	dia  string
	emu  sync.Mutex // guards est (lock order: mu, then emu)
	est  map[estKey]*estAcc

	// Rotation state: trocaMu serializes swaps (one at a time) and guards
	// rotPorNode/rotHora. Never taken while holding mu... except mu is taken
	// inside trocaMu, never the reverse.
	trocaMu    sync.Mutex
	rotPorNode map[string]time.Time
	paradoEm   map[string]time.Time // chave|motivo -> último tribunal_parado; guarda trocaMu
	rotHora    []time.Time

	// IP único: ipConta/ipPausa/ipEv guardados por mu; ipMu = um ciclo por vez.
	ipMu    sync.Mutex
	ipConta map[string]ipMedido  // conta -> última medição
	ipPausa map[string]time.Time // tag -> pausa após ip_unico_falhou
	ipEv    map[string]time.Time // dedup de eventos (1/h)

	purgeAt time.Time // última poda do histórico de bloqueios

	// Snapshot do Sync central. Ordem de lock: mu, depois cmu.
	cmu  sync.Mutex
	cen  state.Central
	cdoc *centralDoc
}

// RetencaoHistorico é por quanto tempo os bloqueios liberados ficam no histórico.
const RetencaoHistorico = 30 * 24 * time.Hour

// New loads config, blocks and today's usage from the store.
func New(be Backend, st Store, opt Options) (*Manager, error) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("-03", -3*3600) // Brazil has no DST since 2019
	}
	now := time.Now
	if opt.Now != nil {
		now = opt.Now
	}
	m := &Manager{be: be, st: st, opt: opt, now: now, loc: loc,
		cfg: Config{Padrao: DefaultLimites}, res: map[rkey]*reserva{}, suja: map[rkey]bool{},
		bloq: map[bkey]state.Bloqueio{}, uso: map[bkey]int{}, est: map[estKey]*estAcc{}}
	if m.yml, err = st.GetTribunaisConfig(); err != nil {
		return nil, err
	}
	if m.cfg, err = ParseConfig([]byte(m.yml)); err != nil {
		return nil, err
	}
	bs, err := st.ListBloqueios()
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		m.bloq[bkey{b.NodeHash, b.Chave}] = b
	}
	m.dia = m.hoje(m.now())
	us, err := st.ListUsoDiario(m.dia)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		m.uso[bkey{u.NodeHash, u.Chave}] = u.N
	}
	if m.opt.RotacaoPorNodeMin <= 0 {
		m.opt.RotacaoPorNodeMin = defaultRotacaoPorNodeMin
	}
	if m.opt.RotacaoPorHora <= 0 {
		m.opt.RotacaoPorHora = defaultRotacaoPorHora
	}
	if m.opt.IPUnicoIntervalo <= 0 {
		m.opt.IPUnicoIntervalo = defaultIPUnicoIntervalo
	}
	if m.opt.IPUnicoMaxTentativas <= 0 {
		m.opt.IPUnicoMaxTentativas = defaultIPUnicoMax
	}
	if m.opt.IPUnicoEspera <= 0 {
		m.opt.IPUnicoEspera = defaultIPUnicoEspera
	}
	if fs, ok := st.(nodestats.FalhasStore); ok {
		if err := nodestats.FalhasGlobal.Load(fs); err != nil {
			log.Printf("reservas: carregar falhas: %v", err)
		}
	}
	if is, ok := st.(nodestats.IPsStore); ok {
		if err := nodestats.IPsVistosGlobal.Load(is); err != nil {
			log.Printf("reservas: carregar ips vistos: %v", err)
		}
	}
	m.carregarRotacoes()
	m.carregarReservas()
	m.carregarCentral()
	return m, nil
}

// Run sweeps expired reservations every 5 s and flushes the hourly
// statistics every 60 s until ctx is done.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	fl := time.NewTicker(60 * time.Second)
	defer fl.Stop()
	rt := time.NewTicker(30 * time.Second)
	defer rt.Stop()
	mt := time.NewTicker(time.Minute)
	defer mt.Stop()
	it := time.NewTicker(m.opt.IPUnicoIntervalo)
	defer it.Stop()
	flush := func() {
		if fs, ok := m.st.(nodestats.FalhasStore); ok {
			if err := nodestats.FalhasGlobal.Flush(fs); err != nil {
				log.Printf("reservas: flush falhas: %v", err)
			}
		}
		if is, ok := m.st.(nodestats.IPsStore); ok {
			if err := nodestats.IPsVistosGlobal.Flush(is); err != nil {
				log.Printf("reservas: flush ips vistos: %v", err)
			}
		}
		if err := m.FlushEstatisticas(); err != nil {
			log.Printf("reservas: flush estatisticas: %v", err)
		}
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			m.flushReservas()
			return
		case <-fl.C:
			flush()
		case <-rt.C:
			m.verificarLeases()
			m.flushReservas()
			m.verificarDuplicados()
		case <-mt.C:
			m.verificarMultiTribunais()
		case <-it.C:
			go m.cicloIPUnico(ctx)
		case <-t.C:
			m.mu.Lock()
			m.limpar(m.now())
			m.mu.Unlock()
		}
	}
}

func (m *Manager) hoje(now time.Time) string { return now.In(m.loc).Format("2006-01-02") }

func (m *Manager) meiaNoite(now time.Time) time.Time {
	n := now.In(m.loc)
	return time.Date(n.Year(), n.Month(), n.Day()+1, 0, 0, 0, 0, m.loc)
}

// limpar drops expired reservations/blocks and rolls the day over. Caller holds mu.
func (m *Manager) limpar(now time.Time) {
	if d := m.hoje(now); d != m.dia {
		m.dia, m.uso = d, map[bkey]int{}
	}
	contas := map[string]bool{}
	var venc [][2]string
	for k, r := range m.res {
		if !r.expira.After(now) {
			delete(m.res, k)
			delete(m.suja, k)
			venc = append(venc, [2]string{k.chave, k.conta})
			contas[r.conta] = true
		}
	}
	m.apagarReservas(venc...)
	for c := range contas {
		m.religar(c)
	}
	for _, b := range m.bloq {
		if b.AteNs <= now.UnixNano() {
			m.liberarBloqueio(b, time.Unix(0, b.AteNs), "sistema", "vencido")
		}
	}
	if now.Sub(m.purgeAt) >= time.Hour {
		m.purgeAt = now
		if err := m.st.PurgeBloqueios(now.Add(-RetencaoHistorico).UnixNano()); err != nil {
			log.Printf("reservas: poda histórico de bloqueios: %v", err)
		}
	}
}

// liberarBloqueio tira b do ar e marca a linha como liberada (histórico). Caller holds mu.
func (m *Manager) liberarBloqueio(b state.Bloqueio, em time.Time, por, motivo string) {
	delete(m.bloq, bkey{b.NodeHash, b.Chave})
	if err := m.st.LiberarBloqueio(b.ID, em.UnixNano(), por, motivo); err != nil {
		log.Printf("reservas: liberar bloqueio %d: %v", b.ID, err)
	}
}

// religar points the account lease at its latest remaining reservation, or
// removes it when none is left. Caller holds mu.
func (m *Manager) religar(conta string) {
	var last *reserva
	for _, r := range m.res {
		if r.conta == conta && (last == nil || r.expira.After(last.expira)) {
			last = r
		}
	}
	if last == nil {
		m.be.DelLease(conta)
		return
	}
	if err := m.be.SetLease(conta, last.node, last.ip, last.expira); err != nil {
		log.Printf("reservas: religar lease %s: %v", conta, err)
	}
}

func (m *Manager) efetivo(chave string) (Efetivo, bool) {
	for _, t := range m.cfg.Tribunais {
		if t.Chave == chave {
			return m.cfg.efetivo(t), true
		}
	}
	return Efetivo{}, false
}

// ipValido reports whether s is a real egress IP (not "" nor the zero Addr's "invalid IP").
func ipValido(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

// agrupar rebuilds the same-current-egress-IP groups from nodes (só para
// ip_compartilhado_com / ip_duplicado). Caller holds mu.
func (m *Manager) agrupar(nodes []NodeInfo) {
	por := map[string][]string{}
	for _, n := range nodes {
		if ipValido(n.IP) {
			por[n.IP] = append(por[n.IP], n.Hash)
		}
	}
	m.grp = map[string][]string{}
	for _, hs := range por {
		if len(hs) > 1 {
			for _, h := range hs {
				m.grp[h] = hs
			}
		}
	}
}

// irmaos lists the nodes whose slots, usage and blocks count together with
// node: só o próprio. O IP de egress de uma estação NordVPN varia, então vaga,
// teto e bloqueio são por NODE; o teto real por IP fica com o Sync central.
func (m *Manager) irmaos(node string) []string { return []string{node} }

// blocoDe returns the active block of chave that applies to node: its own or a
// same-IP sibling's (the one ending last). Caller holds mu.
func (m *Manager) blocoDe(node, chave string, now time.Time) (state.Bloqueio, bool) {
	var best state.Bloqueio
	found := false
	for _, h := range m.irmaos(node) {
		if b, ok := m.bloq[bkey{h, chave}]; ok && b.AteNs > now.UnixNano() && (!found || b.AteNs > best.AteNs) {
			best, found = b, true
		}
	}
	return best, found
}

func (m *Manager) bloqueado(node, chave string, now time.Time) (time.Time, bool) {
	b, ok := m.blocoDe(node, chave, now)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(0, b.AteNs), true
}

// usoIP is today's usage of chave summed over every node sharing node's egress IP.
func (m *Manager) usoIP(node, chave string) int {
	n := 0
	for _, h := range m.irmaos(node) {
		n += m.uso[bkey{h, chave}]
	}
	return n
}

// ocupacao counts active reservations per node for a chave, and the soonest expiry.
func (m *Manager) ocupacao(chave string) (map[string]int, map[string]time.Time) {
	occ, soon := map[string]int{}, map[string]time.Time{}
	for _, r := range m.res {
		if r.chave != chave {
			continue
		}
		occ[r.node]++
		if s, ok := soon[r.node]; !ok || r.expira.Before(s) {
			soon[r.node] = r.expira
		}
	}
	return occ, soon
}

type motivo struct {
	cod    string
	quando time.Time
}

// avaliar says whether n has a free slot for ef, or why not.
func (m *Manager) avaliar(ef Efetivo, n NodeInfo, occ map[string]int, soon map[string]time.Time, now time.Time) (bool, motivo) {
	if ate, ok := m.bloqueado(n.Hash, ef.Chave, now); ok {
		return false, motivo{"bloqueado", ate}
	}
	if t := ef.Limites.TetoDiarioPorIP; t > 0 && m.usoIP(n.Hash, ef.Chave) >= t {
		return false, motivo{"teto_diario", m.meiaNoite(now)}
	}
	if occ[n.Hash] >= ef.Limites.VagasPorIP {
		return false, motivo{"sem_vaga", soon[n.Hash]}
	}
	return true, motivo{}
}

// escolher picks among free nodes: lowest priority; equal weights → least
// occupied (random tie-break); uneven weights → weighted draw.
func escolher(livres []NodeInfo, occ map[string]int) NodeInfo {
	minP := livres[0].Priority
	for _, n := range livres {
		minP = min(minP, n.Priority)
	}
	var set []NodeInfo
	uniform, total := true, 0
	for _, n := range livres {
		if n.Priority != minP {
			continue
		}
		n.Weight = max(n.Weight, 1)
		if len(set) > 0 && n.Weight != set[0].Weight {
			uniform = false
		}
		set = append(set, n)
		total += n.Weight
	}
	if !uniform {
		x := rand.IntN(total)
		for _, n := range set {
			if x < n.Weight {
				return n
			}
			x -= n.Weight
		}
	}
	best := occ[set[0].Hash]
	for _, n := range set {
		best = min(best, occ[n.Hash])
	}
	var ties []NodeInfo
	for _, n := range set {
		if occ[n.Hash] == best {
			ties = append(ties, n)
		}
	}
	return ties[rand.IntN(len(ties))]
}

func (m *Manager) proxyURL(conta string) string {
	u, err := url.Parse(m.opt.ProxyURL)
	if err != nil {
		return m.opt.ProxyURL
	}
	u.User = url.User("publica." + conta)
	return u.String()
}

func (m *Manager) resposta(r *reserva, ef Efetivo) *Reserva {
	return &Reserva{Chave: r.chave, Conta: r.conta, Saida: r.node, SaidaTag: r.tag, Numero: r.numero, IP: r.ip,
		ExpiraEm: r.expira.UTC().Format(time.RFC3339), ProxyURL: m.proxyURL(r.conta), Maquina: m.opt.Maquina,
		VagasPorIP: ef.Limites.VagasPorIP, IntervaloS: ef.Limites.IntervaloS, Tipo: r.tipo}
}

func rfc(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// Reservar grants (or renews) a slot. Atomic under m.mu. Grants and 409
// refusals feed the hourly statistics.
func (m *Manager) Reservar(p Pedido) (*Reserva, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res, err := m.reservar(p)
	var e *Erro
	switch {
	case err == nil:
		m.contar(p.Chave, func(a *estAcc) { a.reservas++ })
	case errors.As(err, &e) && e.Status == 409:
		m.contar(p.Chave, func(a *estAcc) { a.recusas[e.Codigo]++ })
	}
	return res, err
}

func (m *Manager) reservar(p Pedido) (*Reserva, error) {
	now := m.now()
	m.limpar(now)

	ef, ok := m.efetivo(p.Chave)
	if !ok {
		return nil, erro(404, "chave_desconhecida", "chave não configurada: "+p.Chave)
	}
	if !ef.Ativo {
		return nil, erro(409, "tribunal_inativo", "tribunal desativado: "+p.Chave)
	}
	if e := p.Recusado(); e != nil {
		return nil, e
	}
	if p.Conta == "" || p.TTLSegundos <= 0 {
		return nil, erro(400, "invalido", "conta e ttl_segundos (>0) são obrigatórios")
	}
	exp := now.Add(time.Duration(p.TTLSegundos) * time.Second)
	nodes := m.be.Nodes()
	byHash := make(map[string]NodeInfo, len(nodes))
	for _, n := range nodes {
		byHash[n.Hash] = n
	}
	m.agrupar(nodes)

	k := rkey{p.Chave, p.Conta}
	if cur := m.res[k]; cur != nil {
		n, ok := byHash[cur.node]
		if _, blk := m.bloqueado(cur.node, p.Chave, now); ok && n.Healthy && !blk && ef.aceita(n.Tipo, n.Pool) {
			if err := m.be.SetLease(cur.conta, cur.node, cur.ip, exp); err != nil {
				return nil, erro(500, "interno", err.Error())
			}
			cur.expira = exp
			m.suja[k] = true
			return m.resposta(cur, ef), nil
		}
		delete(m.res, k)
		delete(m.suja, k)
		m.apagarReservas([2]string{k.chave, k.conta})
	}

	var only string
	if p.MesmaSaida {
		var last *reserva
		for _, r := range m.res {
			if r.conta == p.Conta && (last == nil || r.expira.After(last.expira)) {
				last = r
			}
		}
		if last != nil {
			only = last.node
		}
	}

	occ, soon := m.ocupacao(p.Chave)
	var livres []NodeInfo
	var pior *motivo
	doTipo, doPool := 0, 0
	for _, n := range nodes {
		if !n.Healthy || !ef.aceitaTipo(n.Tipo) || (ef.PrioridadeMax != nil && n.Priority > *ef.PrioridadeMax) {
			continue
		}
		doTipo++
		if !ef.aceitaPool(n.Pool) {
			continue
		}
		doPool++
		if only != "" && n.Hash != only {
			continue
		}
		if ok, mt := m.avaliar(ef, n, occ, soon, now); ok {
			livres = append(livres, n)
		} else if pior == nil || mt.quando.Before(pior.quando) {
			pior = &mt
		}
	}
	if doTipo == 0 && len(ef.TiposAceitos) > 0 {
		return nil, erro(409, "sem_saida_do_tipo", "nenhuma saída no ar dos tipos aceitos: "+strings.Join(ef.TiposAceitos, ", "))
	}
	if doPool == 0 && len(ef.PoolsAceitos) > 0 {
		return nil, erro(409, "sem_saida_do_pool", "nenhuma saída no ar dos pools aceitos: "+strings.Join(ef.PoolsAceitos, ", "))
	}
	if len(livres) == 0 {
		e := erro(409, "sem_vaga", "")
		if pior != nil {
			e.Codigo, e.ProximaVagaEm = pior.cod, rfc(pior.quando)
		}
		if only != "" {
			e.Codigo = "sem_vaga_na_saida"
		}
		return nil, e
	}

	n := escolher(livres, occ)
	r := &reserva{chave: p.Chave, conta: p.Conta, node: n.Hash, tag: n.Tag, ip: n.IP, tipo: n.Tipo, numero: n.Numero, expira: exp, criada: now}
	if err := m.be.SetLease(r.conta, r.node, r.ip, exp); err != nil {
		return nil, erro(500, "interno", err.Error())
	}
	m.res[k] = r
	delete(m.suja, k)
	if err := m.st.UpsertReservas([]state.Reserva{paraLinha(r)}); err != nil {
		log.Printf("reservas: persist reserva %s/%s: %v", r.chave, r.conta, err)
	}
	m.uso[bkey{n.Hash, p.Chave}]++
	if err := m.st.IncUsoDiario(m.dia, n.Hash, p.Chave); err != nil {
		log.Printf("reservas: persist uso diario: %v", err)
	}
	return m.resposta(r, ef), nil
}

// Liberar drops a reservation (idempotent) and fixes the account lease.
func (m *Manager) Liberar(chave, conta string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := rkey{chave, conta}
	delete(m.res, k)
	delete(m.suja, k)
	m.apagarReservas([2]string{chave, conta})
	m.religar(conta)
}

// ChavePonte é a chave técnica da fixação de ponte: não é tribunal, nunca dispara
// rotação automática e fica fora das contagens de tribunais.
const (
	ChavePonte  = "0.00:PONTE"
	RotuloPonte = "fixação de ponte"
)

// EhTecnica: toda chave do "tribunal" 0.00 (0.00:PONTE, 0.00:PONTE_ISP...) é técnica.
func EhTecnica(chave string) bool { return strings.HasPrefix(chave, "0.00:") }

func rotuloDe(chave, rotulo string) string {
	if EhTecnica(chave) {
		return RotuloPonte
	}
	return rotulo
}

// BloqueioPedido is the POST /bloqueios body. Saida é "<lista>/<tag>", hash ou
// o IP de egress atual; o fim vem de Minutos ou de Ate (RFC3339), não de ambos.
type BloqueioPedido struct {
	Saida     string `json:"saida"`
	Chave     string `json:"chave"`
	Minutos   int    `json:"minutos"`
	Ate       string `json:"ate"`
	Motivo    string `json:"motivo"`
	Evidencia string `json:"evidencia"`
	Origem    string `json:"origem"` // sync-out | central | manual (default central)
}

// BloqueioResp is the 201 body.
type BloqueioResp struct {
	Saida string `json:"saida"`
	Chave string `json:"chave"`
	IP    string `json:"ip"`
	Ate   string `json:"ate"`
	// Bloqueados lista todo node bloqueado (saida = IP pode casar com vários).
	Bloqueados []BloqueioResp `json:"bloqueados,omitempty"`
}

// acharTodos resolve saida (hash, tag ou IP) em todos os nodes que casam. Um IP
// casa com o IP atual e com qualquer IP visto nas últimas 24 h (ips_vistos).
func acharTodos(nodes []NodeInfo, saida string) []NodeInfo {
	if n, ok := achar(nodes, saida); ok && net.ParseIP(saida) == nil {
		return []NodeInfo{n}
	}
	if net.ParseIP(saida) == nil {
		return nil
	}
	var out []NodeInfo
	for _, n := range nodes {
		if n.IP == saida || nodestats.IPsVistosGlobal.Tem(n.Hash, saida) {
			out = append(out, n)
		}
	}
	return out
}

func achar(nodes []NodeInfo, saida string) (NodeInfo, bool) {
	for _, n := range nodes {
		if n.Hash == saida {
			return n, true
		}
	}
	for _, n := range nodes {
		if n.Tag == saida {
			return n, true
		}
	}
	if net.ParseIP(saida) != nil { // IP de egress atual
		var found NodeInfo
		ok := false
		for _, n := range nodes {
			if n.IP == saida && (!ok || (n.Healthy && !found.Healthy)) {
				found, ok = n, true
			}
		}
		return found, ok
	}
	return NodeInfo{}, false
}

func origemValida(o string) bool { return o == "sync-out" || o == "central" || o == "manual" }

// bloquear blocks (node, chave) until p.Ate or for minutos (default: descanso_minutos
// of the chave). Idempotent: an active block is only extended, never duplicated.
// Bloquear (rotacao.go) wraps it with the auto-rotation check.
func (m *Manager) bloquear(p BloqueioPedido) (*BloqueioResp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	ef, ok := m.efetivo(p.Chave)
	if !ok {
		return nil, erro(404, "chave_desconhecida", "chave não configurada: "+p.Chave)
	}
	if p.Origem == "" {
		p.Origem = "central"
	}
	if !origemValida(p.Origem) {
		return nil, erro(400, "invalido", "origem deve ser sync-out, central ou manual")
	}
	if p.Minutos < 0 || (p.Ate != "" && p.Minutos != 0) {
		return nil, erro(400, "invalido", "minutos deve ser >= 0 e não vem junto de ate")
	}
	var ate time.Time
	if p.Ate != "" {
		t, err := time.Parse(time.RFC3339, p.Ate)
		if err != nil || !t.After(now) {
			return nil, erro(400, "invalido", "ate deve ser RFC3339 no futuro")
		}
		ate = t
	}
	nodes := m.be.Nodes()
	m.agrupar(nodes)
	alvos := acharTodos(nodes, p.Saida)
	if len(alvos) == 0 {
		return nil, erro(404, "saida_desconhecida", "saída não encontrada: "+p.Saida)
	}
	if ate.IsZero() {
		mins := p.Minutos
		if mins == 0 {
			mins = ef.Limites.DescansoMinutos
		}
		ate = now.Add(time.Duration(mins) * time.Minute)
	}
	var resp *BloqueioResp
	for _, n := range alvos {
		r, err := m.bloquearNode(n, p, ate, now)
		if err != nil {
			return nil, err
		}
		if resp == nil {
			c := *r
			resp = &c
		}
		resp.Bloqueados = append(resp.Bloqueados, *r)
	}
	return resp, nil
}

// bloquearNode blocks (n, p.Chave) until ate; an active block is only extended. Caller holds mu.
func (m *Manager) bloquearNode(n NodeInfo, p BloqueioPedido, ate, now time.Time) (*BloqueioResp, error) {
	k := bkey{n.Hash, p.Chave}
	b, existe := m.bloq[k]
	if existe {
		if ate.UnixNano() > b.AteNs {
			if err := m.st.UpdateBloqueioAte(b.ID, ate.UnixNano(), p.Motivo, p.Evidencia); err != nil {
				return nil, erro(500, "interno", err.Error())
			}
			b.AteNs = ate.UnixNano()
			if p.Motivo != "" {
				b.Motivo = p.Motivo
			}
			if p.Evidencia != "" {
				b.Evidencia = p.Evidencia
			}
		}
	} else {
		b = state.Bloqueio{NodeHash: n.Hash, Chave: p.Chave, IP: n.IP, InicioNs: now.UnixNano(), AteNs: ate.UnixNano(),
			Motivo: p.Motivo, Evidencia: p.Evidencia, Origem: p.Origem}
		id, err := m.st.InsertBloqueio(b)
		if err != nil {
			return nil, erro(500, "interno", err.Error())
		}
		b.ID = id
	}
	m.bloq[bkey{b.NodeHash, p.Chave}] = b
	m.contar(p.Chave, func(a *estAcc) { a.bloqueios++ })
	return &BloqueioResp{Saida: n.Hash, Chave: p.Chave, IP: b.IP, Ate: time.Unix(0, b.AteNs).UTC().Format(time.RFC3339)}, nil
}

// Desbloquear releases a block (idempotent). saida is a hash, tag or IP (current or seen).
func (m *Manager) Desbloquear(saida, chave string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	hash := saida
	nodes := m.be.Nodes()
	m.agrupar(nodes)
	hashes := []string{hash}
	if alvos := acharTodos(nodes, saida); len(alvos) > 0 {
		hashes = hashes[:0]
		for _, n := range alvos {
			hashes = append(hashes, n.Hash)
		}
	}
	for _, h := range hashes {
		if b, ok := m.bloq[bkey{h, chave}]; ok {
			m.liberarBloqueio(b, m.now(), "central", "desbloqueio")
		}
	}
	return nil
}

// LiberarID releases the active block id on behalf of por, with a mandatory motivo.
func (m *Manager) LiberarID(id int64, por, motivo string) error {
	if strings.TrimSpace(motivo) == "" {
		return erro(400, "invalido", "motivo é obrigatório")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	for _, b := range m.bloq {
		if b.ID == id {
			m.liberarBloqueio(b, now, por, motivo)
			return nil
		}
	}
	return erro(404, "bloqueio_desconhecido", "bloqueio ativo não encontrado")
}

// --- GET /blacklist ---

type BlacklistItem struct {
	ID                int64        `json:"id"`
	IP                string       `json:"ip"`
	Saida             string       `json:"saida"`
	SaidaTag          string       `json:"saida_tag"`
	Numero            int          `json:"numero"`
	Tipo              string       `json:"tipo"`
	Pool              string       `json:"pool"`
	Chave             string       `json:"chave"`
	Tribunal          TribunalNome `json:"tribunal"`
	Rotulo            string       `json:"rotulo"`
	Motivo            string       `json:"motivo"`
	Evidencia         string       `json:"evidencia"`
	Origem            string       `json:"origem"`
	Inicio            string       `json:"inicio"` // "" quando desconhecido (bloqueio anterior à migração 21)
	Fim               string       `json:"fim"`
	SegundosRestantes int          `json:"segundos_restantes"`
	Vezes7d           int          `json:"vezes_7d"`
	Saidas            []string     `json:"saidas"` // tags de todas as saídas com este IP
}

type BlacklistResumo struct {
	IPsBarrados    int      `json:"ips_barrados"`
	Tribunais      int      `json:"tribunais"`
	ChavesSemSaida []string `json:"chaves_sem_saida"`
}

type BlacklistResp struct {
	Items  []BlacklistItem `json:"items"`
	Resumo BlacklistResumo `json:"resumo"`
}

// Blacklist lists the active blocks (filters are exact matches, "" = any), by fim asc.
// The resumo always covers all active blocks.
func (m *Manager) Blacklist(chave, motivo, tipo string) BlacklistResp {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	nodes := m.be.Nodes()
	byHash := make(map[string]NodeInfo, len(nodes))
	for _, n := range nodes {
		byHash[n.Hash] = n
	}
	desde := now.Add(-7 * 24 * time.Hour).UnixNano()
	bs := make([]state.Bloqueio, 0, len(m.bloq))
	for _, b := range m.bloq {
		bs = append(bs, b)
	}
	sort.Slice(bs, func(i, j int) bool {
		if bs[i].AteNs != bs[j].AteNs {
			return bs[i].AteNs < bs[j].AteNs
		}
		return bs[i].ID < bs[j].ID
	})
	m.agrupar(nodes)
	resp := BlacklistResp{Items: []BlacklistItem{}, Resumo: BlacklistResumo{ChavesSemSaida: []string{}}}
	ips, chaves := map[string]bool{}, map[string]bool{}
	for _, b := range bs {
		if !EhTecnica(b.Chave) {
			chaves[b.Chave] = true
			if b.IP != "" {
				ips[b.IP] = true
			} else {
				ips[b.NodeHash] = true
			}
		}
		n := byHash[b.NodeHash]
		if (chave != "" && b.Chave != chave) || (motivo != "" && b.Motivo != motivo) || (tipo != "" && n.Tipo != tipo) {
			continue
		}
		rotulo := b.Chave
		if ef, ok := m.efetivo(b.Chave); ok {
			rotulo = ef.Rotulo
		}
		rotulo = rotuloDe(b.Chave, rotulo)
		vezes := 1
		if b.IP != "" {
			if c, err := m.st.CountBloqueiosDesde(b.IP, b.Chave, desde); err != nil {
				log.Printf("reservas: contar bloqueios 7d: %v", err)
			} else {
				vezes = c
			}
		}
		ate := time.Unix(0, b.AteNs)
		it := BlacklistItem{ID: b.ID, IP: b.IP, Saida: b.NodeHash, SaidaTag: n.Tag, Numero: n.Numero, Tipo: n.Tipo, Pool: n.Pool, Chave: b.Chave, Tribunal: NomeTribunal(b.Chave), Rotulo: rotulo,
			Motivo: b.Motivo, Evidencia: b.Evidencia, Origem: b.Origem, Fim: ate.UTC().Format(time.RFC3339),
			SegundosRestantes: int(ate.Sub(now).Seconds()), Vezes7d: vezes, Saidas: []string{}}
		for _, h := range m.irmaos(b.NodeHash) {
			if o, ok := byHash[h]; ok {
				it.Saidas = append(it.Saidas, o.Tag)
			}
		}
		sort.Strings(it.Saidas)
		if b.InicioNs > 0 {
			it.Inicio = time.Unix(0, b.InicioNs).UTC().Format(time.RFC3339)
		}
		resp.Items = append(resp.Items, it)
	}
	resp.Resumo.IPsBarrados, resp.Resumo.Tribunais = len(ips), len(chaves)
	for _, ef := range m.cfg.Efetivos() {
		if EhTecnica(ef.Chave) {
			continue
		}
		elegiveis, barradas := 0, 0
		for _, n := range nodes {
			if !n.Healthy || !ef.aceita(n.Tipo, n.Pool) || (ef.PrioridadeMax != nil && n.Priority > *ef.PrioridadeMax) {
				continue
			}
			elegiveis++
			if _, blk := m.bloqueado(n.Hash, ef.Chave, now); blk {
				barradas++
			}
		}
		if elegiveis > 0 && barradas == elegiveis {
			resp.Resumo.ChavesSemSaida = append(resp.Resumo.ChavesSemSaida, ef.Chave)
		}
	}
	sort.Strings(resp.Resumo.ChavesSemSaida)
	return resp
}

// ConfigYAML returns the stored YAML (or the defaults).
func (m *Manager) ConfigYAML() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.yml != "" {
		return m.yml
	}
	b, _ := yaml.Marshal(m.cfg)
	return string(b)
}

// AplicarConfig validates src and, unless dryRun, persists and activates it.
func (m *Manager) AplicarConfig(src []byte, dryRun bool) (Diff, error) {
	next, err := ParseConfig(src)
	if err != nil {
		return Diff{}, erro(400, "config_invalida", err.Error())
	}
	if err := m.poolsExistem(next); err != nil {
		return Diff{}, erro(400, "config_invalida", err.Error())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := DiffConfig(m.cfg, next)
	if dryRun {
		return d, nil
	}
	motivo := next.Motivo
	if motivo == "" {
		motivo = "deploy"
	}
	rows := carimbar(historicoConfig(m.cfg, next), motivo, "sync-central", OrigemDeploy, m.now())
	if err := m.efetivar(next, string(src), rows); err != nil {
		return Diff{}, err
	}
	d.Aplicado = true
	return d, nil
}

// --- GET /tribunais ---

type StatusUso struct {
	Saida    string `json:"saida"`
	SaidaTag string `json:"saida_tag"`
	IP       string `json:"ip"`
	Usos     int    `json:"usos"`
}

type StatusBloqueio struct {
	Saida             string `json:"saida"`
	SaidaTag          string `json:"saida_tag"`
	IP                string `json:"ip"`
	Ate               string `json:"ate"`
	SegundosRestantes int    `json:"segundos_restantes"`
	Motivo            string `json:"motivo"`
}

type StatusReserva struct {
	Conta    string `json:"conta"`
	SaidaTag string `json:"saida_tag"`
	Numero   int    `json:"numero"`
	ExpiraEm string `json:"expira_em"`
}

type StatusTribunal struct {
	Ativo           bool         `json:"ativo"`
	Chave           string       `json:"chave"`
	Tribunal        TribunalNome `json:"tribunal"`
	Rotulo          string       `json:"rotulo"`
	Tecnica         bool         `json:"tecnica,omitempty"` // fixação de ponte, não é tribunal
	Hosts           []string     `json:"hosts"`
	Limites         Limites      `json:"limites"`
	PrioridadeMax   *int         `json:"prioridade_max,omitempty"`
	TiposAceitos    []string     `json:"tipos_aceitos"`
	PoolsAceitos    []string     `json:"pools_aceitos"`
	SaidasElegiveis int          `json:"saidas_elegiveis"`
	Ocupacao        struct {
		Ativas int `json:"ativas"`
		Total  int `json:"total"`
	} `json:"ocupacao"`
	UsoDiario []StatusUso      `json:"uso_diario"`
	Bloqueios []StatusBloqueio `json:"bloqueios"`
	Reservas  []StatusReserva  `json:"reservas"`
}

// Status reports every configured chave.
func (m *Manager) Status() []StatusTribunal {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	nodes := m.be.Nodes()
	byHash := make(map[string]NodeInfo, len(nodes))
	for _, n := range nodes {
		byHash[n.Hash] = n
	}
	out := []StatusTribunal{}
	for _, ef := range m.cfg.Efetivos() {
		st := StatusTribunal{Ativo: ef.Ativo, Chave: ef.Chave, Tribunal: NomeTribunal(ef.Chave), Rotulo: rotuloDe(ef.Chave, ef.Rotulo), Tecnica: EhTecnica(ef.Chave), Hosts: ef.Hosts, Limites: ef.Limites, PrioridadeMax: ef.PrioridadeMax,
			TiposAceitos: append([]string{}, ef.TiposAceitos...), PoolsAceitos: append([]string{}, ef.PoolsAceitos...),
			UsoDiario: []StatusUso{}, Bloqueios: []StatusBloqueio{}, Reservas: []StatusReserva{}}
		elegIP, totIP := map[string]bool{}, map[string]bool{} // IPs distintos, não saídas
		for _, n := range nodes {
			if _, blk := m.bloqueado(n.Hash, ef.Chave, now); n.Healthy && ef.aceita(n.Tipo, n.Pool) && !blk {
				elegIP[n.Hash] = true
			}
			if n.Healthy && (ef.PrioridadeMax == nil || n.Priority <= *ef.PrioridadeMax) && !totIP[n.Hash] {
				totIP[n.Hash] = true
				st.Ocupacao.Total += ef.Limites.VagasPorIP
			}
		}
		st.SaidasElegiveis = len(elegIP)
		for _, r := range m.res {
			if r.chave == ef.Chave {
				st.Ocupacao.Ativas++
				st.Reservas = append(st.Reservas, StatusReserva{r.conta, r.tag, r.numero, r.expira.UTC().Format(time.RFC3339)})
			}
		}
		for k, c := range m.uso {
			if k.chave == ef.Chave {
				n := byHash[k.node]
				st.UsoDiario = append(st.UsoDiario, StatusUso{k.node, n.Tag, n.IP, c})
			}
		}
		for k, b := range m.bloq {
			if k.chave == ef.Chave {
				n := byHash[k.node]
				ate := time.Unix(0, b.AteNs)
				st.Bloqueios = append(st.Bloqueios, StatusBloqueio{k.node, n.Tag, b.IP, ate.UTC().Format(time.RFC3339),
					int(ate.Sub(now).Seconds()), b.Motivo})
			}
		}
		sort.Slice(st.Reservas, func(i, j int) bool { return st.Reservas[i].Conta < st.Reservas[j].Conta })
		sort.Slice(st.UsoDiario, func(i, j int) bool { return st.UsoDiario[i].Saida < st.UsoDiario[j].Saida })
		sort.Slice(st.Bloqueios, func(i, j int) bool { return st.Bloqueios[i].Saida < st.Bloqueios[j].Saida })
		out = append(out, st)
	}
	return out
}

// SetClock replaces the time source (tests).
func (m *Manager) SetClock(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// --- GET /saidas ---

type SaidaBloqueio struct {
	Chave             string `json:"chave"`
	Ate               string `json:"ate"`
	SegundosRestantes int    `json:"segundos_restantes"`
	Motivo            string `json:"motivo"`
}

// Saida is one egress as seen by the Sync central.
type Saida struct {
	Saida          string                  `json:"saida"` // "<subscription>/<tag>" (id estável)
	Hash           string                  `json:"hash"`
	Numero         int                     `json:"numero"`
	Tipo           string                  `json:"tipo"`
	Pool           string                  `json:"pool"`
	Provedor       string                  `json:"provedor"`
	Maquina        string                  `json:"maquina"`
	IP             string                  `json:"ip"`         // último IP medido
	IPsVistos      []nodestats.IPVistoResp `json:"ips_vistos"` // IPs medidos nas últimas 24 h
	Estado         string                  `json:"estado"`     // no_ar | caiu | bloqueado
	Desde          *string                 `json:"desde,omitempty"`
	ReservasAtivas int                     `json:"reservas_ativas"`
	Bloqueios      []SaidaBloqueio         `json:"bloqueios"`
	// IPCompartilhadoCom lista as outras saídas com o mesmo IP de egress.
	IPCompartilhadoCom []string `json:"ip_compartilhado_com,omitempty"`
	// IPConta é o IP medido pelo caminho da conta (o que vale); IP é o do probe.
	IPConta *IPContaResp `json:"ip_conta,omitempty"`
	// Unico é false quando o IP da conta repete em outra saída ativa (ou é proibido).
	Unico bool `json:"unico"`
	nodestats.FalhasResumo
}

// Saidas lists every egress with state, active reservations and blocks.
func (m *Manager) Saidas() []Saida {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	ativas := map[string]int{}
	for _, r := range m.res {
		ativas[r.node]++
	}
	nodes := m.be.Nodes()
	m.agrupar(nodes)
	tags := map[string]string{}
	for _, n := range nodes {
		tags[n.Hash] = n.Tag
	}
	ipc, repetido := m.ipContaDe(now)
	blocks := map[string][]SaidaBloqueio{}
	for k, b := range m.bloq {
		ate := time.Unix(0, b.AteNs)
		blocks[k.node] = append(blocks[k.node], SaidaBloqueio{k.chave, ate.UTC().Format(time.RFC3339), int(ate.Sub(now).Seconds()), b.Motivo})
	}
	out := []Saida{}
	for _, n := range nodes {
		bl := []SaidaBloqueio{}
		var comp []string
		seen := map[string]bool{}
		for _, b := range blocks[n.Hash] {
			if !seen[b.Chave] {
				seen[b.Chave] = true
				bl = append(bl, b)
			}
		}
		for _, h := range m.grp[n.Hash] { // IP de egress atual igual (medido agora)
			if h != n.Hash {
				comp = append(comp, tags[h])
			}
		}
		sort.Strings(comp)
		sort.Slice(bl, func(i, j int) bool { return bl[i].Chave < bl[j].Chave })
		s := Saida{Saida: n.Tag, Hash: n.Hash, Numero: n.Numero, Tipo: n.Tipo, Pool: n.Pool, Provedor: n.Provedor, Maquina: m.opt.Maquina, IP: n.IP, IPsVistos: nodestats.IPsVistosGlobal.Resp(n.Hash),
			Estado: "no_ar", ReservasAtivas: ativas[n.Hash], Bloqueios: bl, IPCompartilhadoCom: comp, IPConta: ipc[n.Hash], Unico: !repetido[n.Hash],
			FalhasResumo: nodestats.FalhasGlobal.Resumo(n.Hash, n.FalhasConsecutivas)}
		switch {
		case !n.Healthy:
			s.Estado, s.Desde = "caiu", rfc(n.Desde)
		case len(bl) > 0:
			s.Estado = "bloqueado"
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Saida < out[j].Saida })
	return out
}

// PoolChecker is optionally implemented by a Backend to validate pool names.
type PoolChecker interface{ PoolExiste(nome string) bool }

// poolsExistem rejects pools_aceitos entries that are not registered pools.
func (m *Manager) poolsExistem(c Config) error {
	pc, ok := m.be.(PoolChecker)
	if !ok {
		return nil
	}
	for i, t := range c.Tribunais {
		for _, p := range t.PoolsAceitos {
			if !pc.PoolExiste(p) {
				return fmt.Errorf("tribunais[%d].pools_aceitos: pool %q não existe", i, p)
			}
		}
	}
	return nil
}

func paraLinha(r *reserva) state.Reserva {
	return state.Reserva{Chave: r.chave, Conta: r.conta, NodeHash: r.node, SaidaTag: r.tag, IP: r.ip,
		CriadaEmNs: r.criada.UnixNano(), ExpiraEmNs: r.expira.UnixNano()}
}

// apagarReservas removes the rows synchronously (rare: release/expiry/replace).
func (m *Manager) apagarReservas(ks ...[2]string) {
	if err := m.st.DeleteReservas(ks); err != nil {
		log.Printf("reservas: apagar reservas: %v", err)
	}
}

// flushReservas writes the TTL renewals/hash moves batched since the last flush.
func (m *Manager) flushReservas() {
	m.mu.Lock()
	var rs []state.Reserva
	for k := range m.suja {
		if r := m.res[k]; r != nil {
			rs = append(rs, paraLinha(r))
		}
	}
	m.suja = map[rkey]bool{}
	m.mu.Unlock()
	if err := m.st.UpsertReservas(rs); err != nil {
		log.Printf("reservas: flush reservas: %v", err)
		m.mu.Lock()
		for _, x := range rs {
			m.suja[rkey{x.Chave, x.Conta}] = true
		}
		m.mu.Unlock()
	}
}

// carregarReservas restores unexpired reservations at boot and relinks the
// account leases. Rows for vanished nodes or already expired are dropped.
func (m *Manager) carregarReservas() {
	rs, err := m.st.ListReservas()
	if err != nil {
		log.Printf("reservas: carregar reservas: %v", err)
		return
	}
	now := m.now()
	nodes := map[string]NodeInfo{}
	for _, n := range m.be.Nodes() {
		nodes[n.Hash] = n
	}
	var descartar [][2]string
	contas := map[string]bool{}
	for _, x := range rs {
		exp := time.Unix(0, x.ExpiraEmNs)
		if !exp.After(now) {
			descartar = append(descartar, [2]string{x.Chave, x.Conta})
			continue
		}
		n, ok := nodes[x.NodeHash]
		if !ok {
			log.Printf("reservas: descartando reserva %s/%s: node %s inexistente", x.Chave, x.Conta, x.NodeHash)
			descartar = append(descartar, [2]string{x.Chave, x.Conta})
			continue
		}
		m.res[rkey{x.Chave, x.Conta}] = &reserva{chave: x.Chave, conta: x.Conta, node: x.NodeHash, tag: x.SaidaTag,
			ip: x.IP, tipo: n.Tipo, numero: n.Numero, expira: exp, criada: time.Unix(0, x.CriadaEmNs)}
		contas[x.Conta] = true
	}
	m.apagarReservas(descartar...)
	for c := range contas {
		m.religar(c)
	}
}
