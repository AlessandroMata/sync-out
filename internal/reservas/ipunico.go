package reservas

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Resinat/Resin/internal/state"
)

// Regra: o IP de uma saída é o medido pelo caminho da CONTA (proxy publica.<conta>);
// duas saídas ativas nunca devem repetir IP, senão rotaciona até ficar único.
const (
	EvIPUnicoFalhou = "ip_unico_falhou"
	EvIPProibido    = "ip_proibido"

	ipMedidoValidade        = 5 * time.Minute
	pausaIPUnico            = 30 * time.Minute
	defaultIPUnicoIntervalo = 2 * time.Minute
	defaultIPUnicoMax       = 6
	defaultIPUnicoEspera    = 15 * time.Second
	medirURLPadrao          = "https://cloudflare.com/cdn-cgi/trace"
	medirTimeout            = 10 * time.Second
	motivoIPUnico           = "ip_unico"
)

// ipMedido é a última medição de uma conta.
type ipMedido struct {
	conta, saida, ip, origem string
	em                       time.Time
}

// IPContaResp é o ip_conta de GET /saidas.
type IPContaResp struct {
	IP       string `json:"ip"`
	Conta    string `json:"conta"`
	MedidoEm string `json:"medido_em"`
	Origem   string `json:"origem"` // central | proprio
}

// IPMedidoPedido é o corpo de POST /api/v1/ip-medido.
type IPMedidoPedido struct {
	Conta    string `json:"conta"`
	IP       string `json:"ip"`
	MedidoEm string `json:"medido_em"`
}

// IPMedidoResp é o 201 de POST /api/v1/ip-medido.
type IPMedidoResp struct {
	Conta    string `json:"conta"`
	Saida    string `json:"saida"`
	IP       string `json:"ip"`
	MedidoEm string `json:"medido_em"`
	Origem   string `json:"origem"`
}

// ipUnicoOptionsFromEnv lê RESIN_IPUNICO_* / RESIN_IPS_PROIBIDOS e o proxy local de medição.
func ipUnicoOptionsFromEnv(o *Options) {
	o.IPUnicoIntervalo = defaultIPUnicoIntervalo
	if d, err := time.ParseDuration(os.Getenv("RESIN_IPUNICO_INTERVALO")); err == nil && d > 0 {
		o.IPUnicoIntervalo = d
	}
	o.IPUnicoMaxTentativas = envInt("RESIN_IPUNICO_MAX_TENTATIVAS", defaultIPUnicoMax)
	for _, ip := range strings.Split(os.Getenv("RESIN_IPS_PROIBIDOS"), ",") {
		if ip = strings.TrimSpace(ip); ip != "" {
			o.IPsProibidos = append(o.IPsProibidos, ip)
		}
	}
	o.MedirProxy = fmt.Sprintf("http://127.0.0.1:%d", envInt("RESIN_PORT", 2260))
	o.MedirToken = os.Getenv("RESIN_PROXY_TOKEN")
}

func (m *Manager) proibido(ip string) bool {
	for _, p := range m.opt.IPsProibidos {
		if p == ip {
			return true
		}
	}
	return false
}

// medirProxy faz 1 GET no cdn-cgi/trace pelo proxy local com usuário publica.<conta>.
func (m *Manager) medirProxy(ctx context.Context, conta string) (string, error) {
	if m.opt.Medir != nil {
		return m.opt.Medir(ctx, conta)
	}
	pu, err := url.Parse(m.opt.MedirProxy)
	if err != nil {
		return "", err
	}
	pu.User = url.UserPassword("publica."+conta, m.opt.MedirToken)
	alvo := m.opt.MedirURL
	if alvo == "" {
		alvo = medirURLPadrao
	}
	cli := &http.Client{Timeout: medirTimeout, Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, alvo, nil)
	if err != nil {
		return "", err
	}
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("trace: status %d", resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if ip, ok := strings.CutPrefix(sc.Text(), "ip="); ok && ipValido(strings.TrimSpace(ip)) {
			return strings.TrimSpace(ip), nil
		}
	}
	return "", fmt.Errorf("trace sem ip")
}

// registrarMedicao guarda a medição da conta contra a saída da reserva atual.
func (m *Manager) registrarMedicao(conta, ip, origem string, em time.Time) (*IPMedidoResp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limpar(m.now())
	r := m.alvoPorConta()[conta]
	if r == nil {
		return nil, erro(404, "conta_sem_reserva", "conta sem reserva ativa: "+conta)
	}
	if m.ipConta == nil {
		m.ipConta = map[string]ipMedido{}
	}
	if old, ok := m.ipConta[conta]; ok && old.em.After(em) {
		return &IPMedidoResp{conta, r.tag, old.ip, old.em.UTC().Format(time.RFC3339), old.origem}, nil
	}
	m.ipConta[conta] = ipMedido{conta: conta, saida: r.node, ip: ip, origem: origem, em: em}
	return &IPMedidoResp{conta, r.tag, ip, em.UTC().Format(time.RFC3339), origem}, nil
}

// IPMedido é o POST /api/v1/ip-medido (medição externa do Sync central).
func (m *Manager) IPMedido(p IPMedidoPedido) (*IPMedidoResp, error) {
	if p.Conta == "" || !ipValido(p.IP) {
		return nil, erro(400, "invalido", "conta e ip válido são obrigatórios")
	}
	em := m.now()
	if p.MedidoEm != "" {
		t, err := time.Parse(time.RFC3339, p.MedidoEm)
		if err != nil {
			return nil, erro(400, "invalido", "medido_em deve ser RFC3339")
		}
		em = t
	}
	return m.registrarMedicao(p.Conta, p.IP, "central", em)
}

// medirContas mede, pelo caminho de cada conta com reserva (só as da saída hash, ou todas se ""),
// em paralelo. Conta sem reserva nunca é medida (criaria lease nova).
func (m *Manager) medirContas(ctx context.Context, hash string) {
	if m.opt.Medir == nil && m.opt.MedirProxy == "" {
		return
	}
	m.mu.Lock()
	m.limpar(m.now())
	var contas []string
	for c, r := range m.alvoPorConta() {
		if hash == "" || r.node == hash {
			contas = append(contas, c)
		}
	}
	m.mu.Unlock()
	sort.Strings(contas)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, c := range contas {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, medirTimeout)
			defer cancel()
			ip, err := m.medirProxy(cctx, c)
			if err != nil { // falha não conta como duplicidade
				log.Printf("reservas: medir ip da conta %s: %v", c, err)
				return
			}
			_, _ = m.registrarMedicao(c, ip, "proprio", m.now())
		}()
	}
	wg.Wait()
}

// analise agrupa as medições válidas (<= 5 min) das contas com reserva.
type analise struct {
	porNode  map[string]ipMedido            // hash -> medição mais recente
	porIP    map[string]map[string][]string // ip -> hash -> contas
	repetido map[string]bool                // hash -> IP repetido ou proibido
}

// analisar: caller holds mu.
func (m *Manager) analisar(now time.Time) analise {
	a := analise{porNode: map[string]ipMedido{}, porIP: map[string]map[string][]string{}, repetido: map[string]bool{}}
	for c, r := range m.alvoPorConta() {
		med, ok := m.ipConta[c]
		if !ok || now.Sub(med.em) > ipMedidoValidade {
			continue
		}
		if cur, ok := a.porNode[r.node]; !ok || med.em.After(cur.em) {
			a.porNode[r.node] = med
		}
		if a.porIP[med.ip] == nil {
			a.porIP[med.ip] = map[string][]string{}
		}
		a.porIP[med.ip][r.node] = append(a.porIP[med.ip][r.node], c)
	}
	for ip, hs := range a.porIP {
		if len(hs) > 1 || m.proibido(ip) {
			for h := range hs {
				a.repetido[h] = true
			}
		}
	}
	return a
}

// problema é um IP medido repetido entre saídas ativas, ou proibido.
type problema struct {
	ip       string
	hashes   []string
	contas   []string
	proibido bool
	reservas map[string]int // hash -> reservas ativas
}

func (m *Manager) problemas(now time.Time) []problema {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limpar(now)
	a := m.analisar(now)
	n := map[string]int{}
	for _, r := range m.res {
		n[r.node]++
	}
	var out []problema
	for ip, hs := range a.porIP {
		if len(hs) < 2 && !m.proibido(ip) {
			continue
		}
		p := problema{ip: ip, proibido: m.proibido(ip), reservas: n}
		for h, cs := range hs {
			p.hashes = append(p.hashes, h)
			p.contas = append(p.contas, cs...)
		}
		sort.Strings(p.hashes)
		sort.Strings(p.contas)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ip < out[j].ip })
	return out
}

func ehDireta(tag string) bool { return strings.Contains(tag, "direta-242") }

// ipUnicoEvento grava o evento no máx. 1x/h por chave. Caller must not hold mu.
func (m *Manager) ipUnicoEvento(chave string, e state.Evento, now time.Time) {
	m.mu.Lock()
	if m.ipEv == nil {
		m.ipEv = map[string]time.Time{}
	}
	if t, ok := m.ipEv[chave]; ok && now.Sub(t) < ipDupDedup {
		m.mu.Unlock()
		return
	}
	m.ipEv[chave] = now
	m.mu.Unlock()
	m.registrar(e)
}

// verificarIPUnico detecta IP repetido/proibido pela medição das contas e
// rotaciona até ficar único. Ações só com RotacaoAuto; os eventos sempre.
func (m *Manager) verificarIPUnico(ctx context.Context) {
	now := m.now()
	porHash := map[string]NodeInfo{}
	for _, n := range m.be.Nodes() {
		porHash[n.Hash] = n
	}
	for _, p := range m.problemas(now) {
		var alvos []NodeInfo
		var ts []string
		for _, h := range p.hashes {
			if n, ok := porHash[h]; ok {
				alvos = append(alvos, n)
				ts = append(ts, n.Tag)
			}
		}
		if len(alvos) == 0 {
			continue
		}
		saidas, contas := strings.Join(ts, ","), strings.Join(p.contas, ",")
		if p.proibido {
			m.ipUnicoEvento("ip_proibido|"+p.ip+"|"+saidas, state.Evento{Tipo: EvIPProibido, Saida: ts[0], IPAntigo: p.ip,
				Conta: contas, Motivo: "IP proibido medido pela conta nas saídas " + saidas}, now)
		} else {
			m.ipUnicoEvento("ip_duplicado|"+p.ip+"|"+saidas, state.Evento{Tipo: EvIPDuplicado, Saida: ts[0], IPAntigo: p.ip,
				Conta: contas, Motivo: "IP " + p.ip + " repetido nas saídas " + saidas + " (contas " + contas + ")"}, now)
		}
		if !m.opt.RotacaoAuto {
			continue
		}
		var cands []NodeInfo // nunca a direta-242
		for _, n := range alvos {
			if !ehDireta(n.Tag) {
				cands = append(cands, n)
			}
		}
		if !p.proibido { // duplicada: só a nordvpn com menos reservas (empate: número maior)
			var c []NodeInfo
			for _, n := range cands {
				if n.Provedor == provedorNordVPN && !m.pausada(n.Tag, now) {
					c = append(c, n)
				}
			}
			sort.SliceStable(c, func(i, j int) bool {
				if p.reservas[c[i].Hash] != p.reservas[c[j].Hash] {
					return p.reservas[c[i].Hash] < p.reservas[c[j].Hash]
				}
				return c[i].Numero > c[j].Numero
			})
			cands = nil
			if len(c) > 0 {
				cands = c[:1]
			}
		}
		for _, n := range cands {
			switch {
			case n.Provedor == provedorNordVPN:
				if !m.pausada(n.Tag, now) {
					m.rotacionarAteUnico(ctx, n, p.ip)
				}
			case p.proibido:
				m.desabilitar(n, p.ip)
			}
		}
	}
}

func (m *Manager) pausada(tag string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return now.Before(m.ipPausa[tag])
}

// desabilitar bloqueia a saída em todos os tribunais por 24 h (IP proibido numa saída não-nordvpn).
func (m *Manager) desabilitar(n NodeInfo, ip string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for _, t := range m.cfg.Tribunais {
		if EhTecnica(t.Chave) {
			continue
		}
		p := BloqueioPedido{Chave: t.Chave, Motivo: "ip_proibido", Evidencia: ip, Origem: "sync-out"}
		if _, err := m.bloquearNode(n, p, now.Add(24*time.Hour), now); err != nil {
			log.Printf("reservas: desabilitar %s: %v", n.Tag, err)
		}
	}
}

func (m *Manager) espera(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(m.opt.IPUnicoEspera):
	}
}

// rotacionarAteUnico troca o IP de n (uma troca por vez, pelo trocaMu) e mede de novo
// pela conta (2 medições espaçadas) até o IP ficar único; teto próprio, depois pausa de 30 min.
func (m *Manager) rotacionarAteUnico(ctx context.Context, n NodeInfo, ip string) {
	for tent := 0; ctx.Err() == nil; tent++ {
		if tent >= m.opt.IPUnicoMaxTentativas {
			m.mu.Lock()
			if m.ipPausa == nil {
				m.ipPausa = map[string]time.Time{}
			}
			m.ipPausa[n.Tag] = m.now().Add(pausaIPUnico)
			m.mu.Unlock()
			m.registrar(state.Evento{Tipo: EvIPUnicoFalhou, Saida: n.Tag, IPAntigo: ip, HashAntigo: n.Hash,
				Motivo: fmt.Sprintf("%d trocas seguidas e o IP continua repetido; pausa de 30 min", tent)})
			return
		}
		m.trocaMu.Lock()
		_, err := m.trocarLocked(n, motivoIPUnico, "")
		m.trocaMu.Unlock()
		if err != nil {
			log.Printf("reservas: ip_unico trocar %s: %v", n.Tag, err)
		}
		cur, ok := achar(m.be.Nodes(), n.Tag)
		if !ok {
			return
		}
		n = cur
		ainda := false
		for i := 0; i < 2; i++ {
			m.espera(ctx)
			m.medirContas(ctx, n.Hash)
			m.mu.Lock()
			ainda = ainda || m.analisar(m.now()).repetido[n.Hash]
			m.mu.Unlock()
		}
		if !ainda {
			return
		}
	}
}

// cicloIPUnico mede as contas e verifica; um ciclo por vez.
func (m *Manager) cicloIPUnico(ctx context.Context) {
	if !m.ipMu.TryLock() {
		return
	}
	defer m.ipMu.Unlock()
	m.medirContas(ctx, "")
	m.verificarIPUnico(ctx)
}

// ipContaDe devolve o ip_conta e o "IP repetido" de cada saída. Caller holds mu.
func (m *Manager) ipContaDe(now time.Time) (map[string]*IPContaResp, map[string]bool) {
	a := m.analisar(now)
	out := map[string]*IPContaResp{}
	for h, med := range a.porNode {
		out[h] = &IPContaResp{IP: med.ip, Conta: med.conta, MedidoEm: med.em.UTC().Format(time.RFC3339), Origem: med.origem}
	}
	return out, a.repetido
}

// IPContaNode devolve o IP medido pela conta na saída hash e se ele é único (true sem medição).
func (m *Manager) IPContaNode(hash string) (*IPContaResp, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ipc, repetido := m.ipContaDe(m.now())
	return ipc[hash], !repetido[hash]
}
