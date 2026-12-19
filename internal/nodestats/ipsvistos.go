package nodestats

import (
	"sort"
	"sync"
	"time"
)

// RetencaoIPsVistos é por quanto tempo um IP medido continua em ips_vistos.
const RetencaoIPsVistos = 24 * time.Hour

// IPVisto é um IP de egress medido num node (VistoEm em ns).
type IPVisto struct {
	NodeHash string
	IP       string
	VistoEm  int64
}

// IPVistoResp é o formato exposto na API.
type IPVistoResp struct {
	IP      string `json:"ip"`
	VistoEm string `json:"visto_em"`
}

// IPsStore persiste os IPs vistos (implementado por state.StateRepo).
type IPsStore interface {
	SaveIPsVistos(up []IPVisto, apagar []string, minNs int64) error
	LoadIPsVistos(minNs int64) ([]IPVisto, error)
}

// IPsVistos guarda, por node, os IPs de egress medidos nas últimas 24 h. As
// estações NordVPN saem por mais de um IP: ninguém deve confiar num IP único.
type IPsVistos struct {
	mu     sync.Mutex
	m      map[string]map[string]int64 // hash -> ip -> visto_em ns
	sujo   map[[2]string]struct{}
	apagar map[string]struct{}
	now    func() time.Time
}

func NewIPsVistos() *IPsVistos {
	return &IPsVistos{m: map[string]map[string]int64{}, sujo: map[[2]string]struct{}{}, apagar: map[string]struct{}{}, now: time.Now}
}

// IPsVistosGlobal é o registro do processo.
var IPsVistosGlobal = NewIPsVistos()

// Registrar acrescenta (ou renova) ip em hash.
func (v *IPsVistos) Registrar(hash, ip string) {
	if hash == "" || ip == "" {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m[hash] == nil {
		v.m[hash] = map[string]int64{}
	}
	v.m[hash][ip] = v.now().UnixNano()
	v.sujo[[2]string{hash, ip}] = struct{}{}
}

// Lista devolve os IPs vistos de hash nas últimas 24 h, do mais recente ao mais antigo.
func (v *IPsVistos) Lista(hash string) []IPVisto {
	v.mu.Lock()
	defer v.mu.Unlock()
	min := v.now().Add(-RetencaoIPsVistos).UnixNano()
	var out []IPVisto
	for ip, t := range v.m[hash] {
		if t >= min {
			out = append(out, IPVisto{NodeHash: hash, IP: ip, VistoEm: t})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].VistoEm != out[j].VistoEm {
			return out[i].VistoEm > out[j].VistoEm
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// Resp é Lista no formato da API (nunca nil).
func (v *IPsVistos) Resp(hash string) []IPVistoResp {
	out := []IPVistoResp{}
	for _, x := range v.Lista(hash) {
		out = append(out, IPVistoResp{IP: x.IP, VistoEm: time.Unix(0, x.VistoEm).UTC().Format(time.RFC3339)})
	}
	return out
}

// Tem diz se ip foi visto em hash nas últimas 24 h.
func (v *IPsVistos) Tem(hash, ip string) bool {
	for _, x := range v.Lista(hash) {
		if x.IP == ip {
			return true
		}
	}
	return false
}

// Esquecer descarta os IPs de hash (troca de IP: o hash antigo some).
func (v *IPsVistos) Esquecer(hash string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, hash)
	for k := range v.sujo {
		if k[0] == hash {
			delete(v.sujo, k)
		}
	}
	v.apagar[hash] = struct{}{}
}

// Load restaura os IPs ainda dentro da retenção.
func (v *IPsVistos) Load(st IPsStore) error {
	rows, err := st.LoadIPsVistos(v.now().Add(-RetencaoIPsVistos).UnixNano())
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, r := range rows {
		if v.m[r.NodeHash] == nil {
			v.m[r.NodeHash] = map[string]int64{}
		}
		if r.VistoEm > v.m[r.NodeHash][r.IP] {
			v.m[r.NodeHash][r.IP] = r.VistoEm
		}
	}
	return nil
}

// Flush grava os IPs sujos e poda o que passou das 24 h (memória e banco).
func (v *IPsVistos) Flush(st IPsStore) error {
	v.mu.Lock()
	min := v.now().Add(-RetencaoIPsVistos).UnixNano()
	for h, ips := range v.m {
		for ip, t := range ips {
			if t < min {
				delete(ips, ip)
			}
		}
		if len(ips) == 0 {
			delete(v.m, h)
		}
	}
	var up []IPVisto
	sujo, apagar := v.sujo, v.apagar
	v.sujo, v.apagar = map[[2]string]struct{}{}, map[string]struct{}{}
	for k := range sujo {
		if t, ok := v.m[k[0]][k[1]]; ok {
			up = append(up, IPVisto{NodeHash: k[0], IP: k[1], VistoEm: t})
		}
	}
	var del []string
	for h := range apagar {
		del = append(del, h)
	}
	v.mu.Unlock()
	if err := st.SaveIPsVistos(up, del, min); err != nil {
		v.mu.Lock()
		for k := range sujo {
			v.sujo[k] = struct{}{}
		}
		for h := range apagar {
			v.apagar[h] = struct{}{}
		}
		v.mu.Unlock()
		return err
	}
	return nil
}
