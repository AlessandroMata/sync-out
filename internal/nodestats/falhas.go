package nodestats

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	horaSeg      = int64(3600)
	retencaoHora = 7 * 24 // retenção: 7 dias
	maxErroRunes = 120
)

// Hora é o balde horário de um node. Falhas conta todas (passivas + probe);
// FalhasProbe é o subconjunto vindo de probe; Sucessos conta passivos + probe.
type Hora struct {
	NodeHash      string
	Hora          int64 // unix, início da hora
	Sucessos      int
	Falhas        int
	FalhasProbe   int
	UltimoErro    string
	UltimaFalhaEm int64 // ns
}

// FalhasStore persiste os baldes (implementado por state.StateRepo).
type FalhasStore interface {
	SaveNodeFalhas(up []Hora, apagar []string, horaMin int64) error
	LoadNodeFalhas(horaMin int64) ([]Hora, error)
}

// FalhasResumo é o bloco exposto na API (NodeSummary e GET /saidas).
type FalhasResumo struct {
	FalhasConsecutivas int     `json:"falhas_consecutivas"`
	Falhas1h           int     `json:"falhas_1h"` // hora corrente
	Falhas24h          int     `json:"falhas_24h"`
	Sucessos24h        int     `json:"sucessos_24h"`
	TaxaFalha24h       float64 `json:"taxa_falha_24h"`
	UltimaFalhaEm      string  `json:"ultima_falha_em,omitempty"`
	UltimoErro         string  `json:"ultimo_erro,omitempty"`
}

// SerieHora é um ponto da série das últimas 24 h (mais antigo primeiro).
type SerieHora struct {
	Hora     string `json:"hora"`
	Sucessos int    `json:"sucessos"`
	Falhas   int    `json:"falhas"`
}

type fkey struct {
	hash string
	hora int64
}

// Falhas guarda contadores por (node, hora) em memória; Flush grava os sujos.
type Falhas struct {
	mu     sync.Mutex
	b      map[string]map[int64]*Hora
	sujo   map[fkey]struct{}
	apagar map[string]struct{}
	now    func() time.Time
}

func NewFalhas() *Falhas {
	return &Falhas{b: map[string]map[int64]*Hora{}, sujo: map[fkey]struct{}{}, apagar: map[string]struct{}{}, now: time.Now}
}

// FalhasGlobal é o contador do processo.
var FalhasGlobal = NewFalhas()

var reIP = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?|(?i:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}`)

// limpaErro deixa só a primeira linha, sem IPs/portas, em ≤120 caracteres.
func limpaErro(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s = reIP.ReplaceAllString(s, "<ip>")
	if utf8.RuneCountInString(s) > maxErroRunes {
		s = string([]rune(s)[:maxErroRunes])
	}
	return s
}

func horaDe(t time.Time) int64 { return t.Unix() / horaSeg * horaSeg }

// Registrar conta um resultado. Chamar só com resultado real (nunca para
// ErrNoAvailableRelay).
func (f *Falhas) Registrar(hash string, ok, probe bool, erro string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	h := horaDe(now)
	m := f.b[hash]
	if m == nil {
		m = map[int64]*Hora{}
		f.b[hash] = m
	}
	b := m[h]
	if b == nil {
		b = &Hora{NodeHash: hash, Hora: h}
		m[h] = b
	}
	if ok {
		b.Sucessos++
	} else {
		b.Falhas++
		if probe {
			b.FalhasProbe++
		}
		b.UltimaFalhaEm = now.UnixNano()
		b.UltimoErro = limpaErro(erro)
	}
	f.sujo[fkey{hash, h}] = struct{}{}
}

// Resumo agrega as últimas 24 h (baldes da hora corrente e 23 anteriores).
func (f *Falhas) Resumo(hash string, consecutivas int) FalhasResumo {
	f.mu.Lock()
	defer f.mu.Unlock()
	cur := horaDe(f.now())
	r := FalhasResumo{FalhasConsecutivas: consecutivas}
	var ult int64
	for h, b := range f.b[hash] {
		if h == cur {
			r.Falhas1h = b.Falhas
		}
		if h > cur-24*horaSeg {
			r.Falhas24h += b.Falhas
			r.Sucessos24h += b.Sucessos
		}
		if b.UltimaFalhaEm > ult {
			ult, r.UltimoErro = b.UltimaFalhaEm, b.UltimoErro
		}
	}
	if tot := r.Falhas24h + r.Sucessos24h; tot > 0 {
		r.TaxaFalha24h = float64(r.Falhas24h) / float64(tot)
	}
	if ult > 0 {
		r.UltimaFalhaEm = time.Unix(0, ult).UTC().Format(time.RFC3339)
	}
	return r
}

// Serie devolve 24 pontos, do mais antigo à hora corrente.
func (f *Falhas) Serie(hash string) []SerieHora {
	f.mu.Lock()
	defer f.mu.Unlock()
	cur := horaDe(f.now())
	out := make([]SerieHora, 24)
	for i := range out {
		h := cur - int64(23-i)*horaSeg
		out[i].Hora = time.Unix(h, 0).UTC().Format(time.RFC3339)
		if b := f.b[hash][h]; b != nil {
			out[i].Sucessos, out[i].Falhas = b.Sucessos, b.Falhas
		}
	}
	return out
}

// Migrar move o histórico do hash antigo para o novo (troca de IP), somando
// se o novo já tinha dados.
func (f *Falhas) Migrar(old, novo string) {
	if old == novo {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	src := f.b[old]
	delete(f.b, old)
	f.apagar[old] = struct{}{}
	if len(src) == 0 {
		return
	}
	dst := f.b[novo]
	if dst == nil {
		dst = map[int64]*Hora{}
		f.b[novo] = dst
	}
	for h, s := range src {
		delete(f.sujo, fkey{old, h})
		d := dst[h]
		if d == nil {
			c := *s
			c.NodeHash = novo
			dst[h] = &c
		} else {
			d.Sucessos += s.Sucessos
			d.Falhas += s.Falhas
			d.FalhasProbe += s.FalhasProbe
			if s.UltimaFalhaEm > d.UltimaFalhaEm {
				d.UltimaFalhaEm, d.UltimoErro = s.UltimaFalhaEm, s.UltimoErro
			}
		}
		f.sujo[fkey{novo, h}] = struct{}{}
	}
}

// Load restaura os baldes ainda dentro da retenção.
func (f *Falhas) Load(st FalhasStore) error {
	rows, err := st.LoadNodeFalhas(f.horaMin())
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range rows {
		m := f.b[r.NodeHash]
		if m == nil {
			m = map[int64]*Hora{}
			f.b[r.NodeHash] = m
		}
		c := r
		m[r.Hora] = &c
	}
	return nil
}

func (f *Falhas) horaMin() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return horaDe(f.now()) - retencaoHora*horaSeg
}

// Flush grava os baldes sujos e aplica a retenção (memória e banco).
func (f *Falhas) Flush(st FalhasStore) error {
	f.mu.Lock()
	min := horaDe(f.now()) - retencaoHora*horaSeg
	for hash, m := range f.b {
		for h := range m {
			if h < min {
				delete(m, h)
			}
		}
		if len(m) == 0 {
			delete(f.b, hash)
		}
	}
	var up []Hora
	sujo, apagar := f.sujo, f.apagar
	f.sujo, f.apagar = map[fkey]struct{}{}, map[string]struct{}{}
	for k := range sujo {
		if b := f.b[k.hash][k.hora]; b != nil {
			up = append(up, *b)
		}
	}
	var del []string
	for h := range apagar {
		del = append(del, h)
	}
	f.mu.Unlock()
	if err := st.SaveNodeFalhas(up, del, min); err != nil {
		f.mu.Lock()
		for k := range sujo {
			f.sujo[k] = struct{}{}
		}
		for h := range apagar {
			f.apagar[h] = struct{}{}
		}
		f.mu.Unlock()
		return err
	}
	return nil
}
