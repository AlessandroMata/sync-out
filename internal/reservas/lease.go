package reservas

import (
	"log"
	"sort"
	"time"

	"github.com/Resinat/Resin/internal/state"
)

// Motivos de reserva_realocada.
const (
	MotivoSaidaIndisponivel = "saida_indisponivel"
	MotivoSemVaga           = "sem_vaga"
)

// alvoPorConta é, por conta, a reserva que a lease deve seguir (a de maior
// validade, a mesma que religar escolhe). Caller holds mu.
func (m *Manager) alvoPorConta() map[string]*reserva {
	alvo := map[string]*reserva{}
	for _, r := range m.res {
		if c := alvo[r.conta]; c == nil || r.expira.After(c.expira) {
			alvo[r.conta] = r
		}
	}
	return alvo
}

// verificarLeases (a cada 30 s) faz a lease das contas com reserva ativa seguir
// a reserva, que é a fonte: se o node da reserva está no ar, a lease volta para
// ele; se caiu (o roteador moveu a lease), a reserva é realocada junto com a lease.
func (m *Manager) verificarLeases() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.limpar(now)
	alvo := m.alvoPorConta()
	if len(alvo) == 0 {
		return
	}
	nodes := m.be.Nodes()
	byHash := make(map[string]NodeInfo, len(nodes))
	for _, n := range nodes {
		byHash[n.Hash] = n
	}
	m.agrupar(nodes)
	contas := make([]string, 0, len(alvo))
	for c := range alvo {
		contas = append(contas, c)
	}
	sort.Strings(contas)
	for _, c := range contas {
		r := alvo[c]
		if h, ok := m.be.LeaseNode(c); ok && h == r.node {
			r.semVaga = false
			continue
		}
		if n, ok := byHash[r.node]; ok && n.Healthy {
			if ipValido(n.IP) && n.IP != r.ip {
				r.ip = n.IP
				m.suja[rkey{r.chave, r.conta}] = true
			}
			if err := m.be.SetLease(r.conta, r.node, r.ip, r.expira); err != nil {
				log.Printf("reservas: religar lease %s: %v", r.conta, err)
				continue
			}
			r.semVaga = false
			continue
		}
		m.realocar(r, nodes, now)
	}
}

// realocar moves reserva r (whose node is down) to another eligible node with a
// free slot, together with the lease. Without a slot the lease stays where the
// router put it and r is marked semVaga. Caller holds mu.
func (m *Manager) realocar(r *reserva, nodes []NodeInfo, now time.Time) {
	ef, ok := m.efetivo(r.chave)
	if !ok {
		return
	}
	occ, soon := m.ocupacao(r.chave)
	var livres []NodeInfo
	for _, n := range nodes {
		if n.Hash == r.node || !n.Healthy || !ef.aceitaTipo(n.Tipo) || !ef.aceitaPool(n.Pool) ||
			(ef.PrioridadeMax != nil && n.Priority > *ef.PrioridadeMax) {
			continue
		}
		if ok, _ := m.avaliar(ef, n, occ, soon, now); ok {
			livres = append(livres, n)
		}
	}
	ev := state.Evento{Tipo: EvReservaRealocada, Saida: r.tag, Chave: r.chave, Conta: r.conta, HashAntigo: r.node, IPAntigo: r.ip}
	if len(livres) == 0 {
		if !r.semVaga {
			r.semVaga = true
			ev.Motivo = MotivoSemVaga
			m.registrar(ev)
		}
		return
	}
	n := escolher(livres, occ)
	if err := m.be.SetLease(r.conta, n.Hash, n.IP, r.expira); err != nil {
		log.Printf("reservas: realocar lease %s: %v", r.conta, err)
		return
	}
	r.node, r.tag, r.ip, r.tipo, r.numero, r.semVaga = n.Hash, n.Tag, n.IP, n.Tipo, n.Numero, false
	if err := m.st.UpsertReservas([]state.Reserva{paraLinha(r)}); err != nil {
		log.Printf("reservas: persist reserva %s/%s: %v", r.chave, r.conta, err)
	}
	m.uso[bkey{n.Hash, r.chave}]++
	if err := m.st.IncUsoDiario(m.dia, n.Hash, r.chave); err != nil {
		log.Printf("reservas: persist uso diario: %v", err)
	}
	ev.Motivo, ev.HashNovo, ev.IPNovo = MotivoSaidaIndisponivel, n.Hash, n.IP
	m.registrar(ev)
}

// ReservaAuditoria é uma linha de GET /api/v1/reservas.
type ReservaAuditoria struct {
	Chave      string `json:"chave"`
	Conta      string `json:"conta"`
	Saida      string `json:"saida"`
	Numero     int    `json:"numero"`
	IP         string `json:"ip"`
	LeaseSaida string `json:"lease_saida"`
	Coerente   bool   `json:"coerente"`
	SemVaga    bool   `json:"sem_vaga,omitempty"`
	ExpiraEm   string `json:"expira_em"`
}

// Reservas lista as reservas ativas com o node da lease da conta, para auditoria.
func (m *Manager) Reservas() []ReservaAuditoria {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limpar(m.now())
	alvo := m.alvoPorConta()
	out := []ReservaAuditoria{}
	for _, r := range m.res {
		lease, _ := m.be.LeaseNode(r.conta)
		out = append(out, ReservaAuditoria{Chave: r.chave, Conta: r.conta, Saida: r.node, Numero: r.numero, IP: r.ip,
			LeaseSaida: lease, Coerente: lease != "" && lease == alvo[r.conta].node && !alvo[r.conta].semVaga,
			SemVaga: r.semVaga, ExpiraEm: r.expira.UTC().Format(time.RFC3339)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Chave != out[j].Chave {
			return out[i].Chave < out[j].Chave
		}
		return out[i].Conta < out[j].Conta
	})
	return out
}
