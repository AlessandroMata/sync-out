package reservas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/state"
)

// OrigemCentral marks history rows that came from the Sync central.
const OrigemCentral = "central"

const (
	centralPath            = "/admin/sync-out/tribunais"
	centralTimeout         = 10 * time.Second
	centralIntervaloPadrao = 5 * time.Minute
)

// CentralStore is the optional persistence of the central snapshot
// (satisfied by *state.StateEngine).
type CentralStore interface {
	GetCentral() (state.Central, error)
	SetCentral(state.Central) error
}

// CentralItem is one tribunal as served by the Sync central. Null limits mean
// "keep the current value".
type CentralItem struct {
	Chave           string   `json:"chave"`
	Rotulo          string   `json:"rotulo"`
	Hosts           []string `json:"hosts"`
	VagasPorIP      *int     `json:"vagas_por_ip"`
	TetoDiarioPorIP *int     `json:"teto_diario_por_ip"`
	DescansoMinutos *int     `json:"descanso_minutos"`
	IntervaloS      *float64 `json:"intervalo_s"`
	TiposAceitos    []string `json:"tipos_aceitos"`
	Ativo           *bool    `json:"ativo"`
	Fonte           string   `json:"fonte"`
	Confianca       any      `json:"confianca"`
	AtualizadoEm    any      `json:"atualizado_em"`
	AtualizadoPor   string   `json:"atualizado_por"`
	Motivo          string   `json:"motivo"`
}

type centralDoc struct {
	Versao    any           `json:"versao"`
	Tribunais []CentralItem `json:"tribunais"`
	Ruins     []string      `json:"-"` // "chave:campo" ignorados no parse
}

// msgRuins is the ultimo_erro of a doc that had ignored fields ("" if none).
func (d *centralDoc) msgRuins() string {
	if d == nil || len(d.Ruins) == 0 {
		return ""
	}
	itens := map[string]bool{}
	for _, r := range d.Ruins {
		itens[r[:strings.LastIndex(r, ":")]] = true
	}
	return fmt.Sprintf("%d itens com campo inválido: %s", len(itens), strings.Join(d.Ruins, ", "))
}

func decNum(raw json.RawMessage, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(dst)
}

// inteiroJSON accepts a JSON number with an exact integer value (3 or 3.0).
func inteiroJSON(raw json.RawMessage) (*int, error) {
	var n *json.Number
	if err := json.Unmarshal(raw, &n); err != nil || n == nil {
		return nil, err
	}
	f, err := strconv.ParseFloat(n.String(), 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) > 1<<31 {
		return nil, errors.New("não é inteiro")
	}
	i := int(f)
	return &i, nil
}

func versaoStr(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}

// parseCentral decodes the central document. A bad field/item does not reject
// the document: it is ignored and listed in Ruins. nil = unusable document.
func parseCentral(js string) *centralDoc {
	if js == "" {
		return nil
	}
	var raw struct {
		Versao    any               `json:"versao"`
		Tribunais []json.RawMessage `json:"tribunais"`
	}
	dec := json.NewDecoder(strings.NewReader(js))
	dec.UseNumber()
	if dec.Decode(&raw) != nil {
		return nil
	}
	d := &centralDoc{Versao: raw.Versao}
	for i, rm := range raw.Tribunais {
		var m map[string]json.RawMessage
		if json.Unmarshal(rm, &m) != nil {
			d.Ruins = append(d.Ruins, fmt.Sprintf("#%d:item", i))
			continue
		}
		var it CentralItem
		ruim := func(campo string) { d.Ruins = append(d.Ruins, it.Chave+":"+campo) }
		if json.Unmarshal(m["chave"], &it.Chave) != nil || it.Chave == "" {
			d.Ruins = append(d.Ruins, fmt.Sprintf("#%d:chave", i))
			continue
		}
		for _, f := range []struct {
			nome string
			dst  any
		}{{"rotulo", &it.Rotulo}, {"hosts", &it.Hosts}, {"intervalo_s", &it.IntervaloS}, {"tipos_aceitos", &it.TiposAceitos},
			{"ativo", &it.Ativo}, {"fonte", &it.Fonte}, {"confianca", &it.Confianca}, {"atualizado_em", &it.AtualizadoEm},
			{"atualizado_por", &it.AtualizadoPor}, {"motivo", &it.Motivo}} {
			if v, ok := m[f.nome]; ok && decNum(v, f.dst) != nil {
				reflect.ValueOf(f.dst).Elem().SetZero() // Unmarshal pode deixar valor parcial
				ruim(f.nome)
			}
		}
		for _, f := range []struct {
			nome string
			dst  **int
		}{{"vagas_por_ip", &it.VagasPorIP}, {"teto_diario_por_ip", &it.TetoDiarioPorIP}, {"descanso_minutos", &it.DescansoMinutos}} {
			if v, ok := m[f.nome]; ok {
				n, err := inteiroJSON(v)
				if err != nil {
					ruim(f.nome)
					continue
				}
				*f.dst = n
			}
		}
		d.Tribunais = append(d.Tribunais, it)
	}
	return d
}

func (it CentralItem) patch() Patch {
	p := Patch{VagasPorIP: it.VagasPorIP, TetoDiarioPorIP: it.TetoDiarioPorIP, DescansoMinutos: it.DescansoMinutos,
		IntervaloS: it.IntervaloS, Ativo: it.Ativo}
	if it.Rotulo != "" {
		p.Rotulo = &it.Rotulo
	}
	if it.Hosts != nil {
		p.Hosts = &it.Hosts
	}
	if it.TiposAceitos != nil {
		p.TiposAceitos = &it.TiposAceitos
	}
	return p
}

// carregarCentral loads the stored snapshot and, when tribunais_config is
// still empty, imports it. Called by New.
func (m *Manager) carregarCentral() {
	cs, ok := m.st.(CentralStore)
	if !ok {
		return
	}
	c, err := cs.GetCentral()
	if err != nil {
		log.Printf("reservas: carregar central: %v", err)
		return
	}
	m.cmu.Lock()
	m.cen, m.cdoc = c, parseCentral(c.JSON)
	m.cmu.Unlock()
	m.importarSeVazio()
}

// importarSeVazio imports every central tribunal when no config was ever
// stored. It never overwrites an existing config.
func (m *Manager) importarSeVazio() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.yml != "" {
		return
	}
	m.cmu.Lock()
	doc := m.cdoc
	m.cmu.Unlock()
	if doc == nil {
		return
	}
	next := m.copiaConfig()
	var rows []state.Historico
	for _, it := range doc.Tribunais {
		if EhTecnica(it.Chave) || indice(next, it.Chave) >= 0 {
			continue
		}
		t := Tribunal{Chave: it.Chave}
		it.patch().aplicar(&t)
		if err := (Config{Padrao: next.Padrao, Tribunais: []Tribunal{t}}).validate(); err != nil {
			log.Printf("reservas: central: ignorando %s: %v", it.Chave, err)
			continue
		}
		next.Tribunais = append(next.Tribunais, t)
		rows = append(rows, state.Historico{Chave: t.Chave, Campo: "chave", Depois: "criada"})
		rows = append(rows, difCampos(t.Chave, nil, &t)...)
	}
	if len(next.Tribunais) == 0 {
		return
	}
	rows = carimbar(rows, "importação inicial do Sync central", "sync-central", OrigemCentral, m.now())
	if err := m.efetivar(next, "", rows); err != nil {
		log.Printf("reservas: importar central: %v", err)
	}
}

func (m *Manager) buscarCentral(ctx context.Context, versao string) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, centralTimeout)
	defer cancel()
	u := strings.TrimRight(m.opt.CentralURL, "/") + centralPath
	if versao != "" {
		u += "?desde_versao=" + url.QueryEscape(versao)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Authorization", "Bearer "+m.opt.CentralToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, true, nil
	case http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return b, false, err
	}
	return nil, false, fmt.Errorf("central respondeu %d", resp.StatusCode)
}

// PollCentral runs one fetch cycle. On failure the last snapshot is kept and
// the error is recorded (ultimo_erro); reservations are never affected.
func (m *Manager) PollCentral(ctx context.Context) error {
	cs, ok := m.st.(CentralStore)
	if !ok || m.opt.CentralURL == "" {
		return nil
	}
	m.cmu.Lock()
	cen, atual := m.cen, m.cdoc
	m.cmu.Unlock()
	body, naoMudou, err := m.buscarCentral(ctx, cen.Versao)
	var doc *centralDoc
	switch {
	case err != nil:
		cen.UltimoErro = err.Error()
	case naoMudou:
		cen.RecebidoEm, cen.UltimoErro = m.now().Unix(), atual.msgRuins()
	default:
		if doc = parseCentral(string(body)); doc == nil {
			err = errors.New("central: resposta inválida")
			cen.UltimoErro = err.Error()
			break
		}
		cen = state.Central{Versao: versaoStr(doc.Versao), RecebidoEm: m.now().Unix(), JSON: string(body), UltimoErro: doc.msgRuins()}
	}
	if e := cs.SetCentral(cen); e != nil {
		log.Printf("reservas: gravar central: %v", e)
	}
	m.cmu.Lock()
	m.cen = cen
	if doc != nil {
		m.cdoc = doc
	}
	m.cmu.Unlock()
	if doc != nil {
		m.importarSeVazio()
	}
	if err != nil {
		log.Printf("reservas: poll central: %v", err)
	}
	return err
}

// RunCentral polls the central every CentralIntervalo (default 5 min) until
// ctx is done. No-op when the URL is empty.
func (m *Manager) RunCentral(ctx context.Context) {
	if m.opt.CentralURL == "" {
		return
	}
	iv := m.opt.CentralIntervalo
	if iv <= 0 {
		iv = centralIntervaloPadrao
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		_ = m.PollCentral(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Divergencia is one field that differs between sync-out and the central.
type Divergencia struct {
	Chave   string `json:"chave"`
	Campo   string `json:"campo"`
	SyncOut any    `json:"sync_out"`
	Central any    `json:"central"`
}

// CentralOut is a central tribunal with its full name.
type CentralOut struct {
	CentralItem
	Tribunal TribunalNome `json:"tribunal"`
}

// CentralResp is the GET /tribunais/central body.
type CentralResp struct {
	Versao       string        `json:"versao"`
	RecebidoEm   string        `json:"recebido_em"`
	UltimoErro   string        `json:"ultimo_erro"`
	Divergencias []Divergencia `json:"divergencias"`
	SoNoCentral  []string      `json:"so_no_central"`
	SoNoSyncOut  []string      `json:"so_no_sync_out"`
	Tribunais    []CentralOut  `json:"tribunais"`
}

func conjunto(a []string) []string {
	out := slices.Clone(a)
	if out == nil {
		out = []string{}
	}
	sort.Strings(out)
	return out
}

func difCentral(ef Efetivo, it CentralItem) []Divergencia {
	var out []Divergencia
	add := func(campo string, so, ce any) { out = append(out, Divergencia{it.Chave, campo, so, ce}) }
	for _, f := range []struct {
		nome string
		c    *int
		so   int
	}{{"vagas_por_ip", it.VagasPorIP, ef.Limites.VagasPorIP}, {"teto_diario_por_ip", it.TetoDiarioPorIP, ef.Limites.TetoDiarioPorIP},
		{"descanso_minutos", it.DescansoMinutos, ef.Limites.DescansoMinutos}} {
		if f.c != nil && *f.c != f.so {
			add(f.nome, f.so, *f.c)
		}
	}
	if it.IntervaloS != nil && math.Abs(*it.IntervaloS-ef.Limites.IntervaloS) > 1e-9 {
		add("intervalo_s", ef.Limites.IntervaloS, *it.IntervaloS)
	}
	if it.TiposAceitos != nil && !slices.Equal(conjunto(it.TiposAceitos), conjunto(ef.TiposAceitos)) {
		add("tipos_aceitos", conjunto(ef.TiposAceitos), conjunto(it.TiposAceitos))
	}
	if it.Ativo != nil && *it.Ativo != ef.Ativo {
		add("ativo", ef.Ativo, *it.Ativo)
	}
	if it.Hosts != nil && !slices.Equal(conjunto(it.Hosts), conjunto(ef.Hosts)) {
		add("hosts", conjunto(ef.Hosts), conjunto(it.Hosts))
	}
	if it.Rotulo != "" && it.Rotulo != ef.Rotulo {
		add("rotulo", ef.Rotulo, it.Rotulo)
	}
	return out
}

// Central compares the last central snapshot with the local config.
func (m *Manager) Central() CentralResp {
	m.cmu.Lock()
	cen, doc := m.cen, m.cdoc
	m.cmu.Unlock()
	m.mu.Lock()
	cfg := m.copiaConfig()
	m.mu.Unlock()
	r := CentralResp{Versao: cen.Versao, UltimoErro: cen.UltimoErro, Divergencias: []Divergencia{},
		SoNoCentral: []string{}, SoNoSyncOut: []string{}, Tribunais: []CentralOut{}}
	if cen.RecebidoEm > 0 {
		r.RecebidoEm = time.Unix(cen.RecebidoEm, 0).UTC().Format(time.RFC3339)
	}
	if doc == nil {
		return r
	}
	noCentral := map[string]bool{}
	for _, it := range doc.Tribunais {
		noCentral[it.Chave] = true
		r.Tribunais = append(r.Tribunais, CentralOut{it, NomeTribunal(it.Chave)})
		if i := indice(cfg, it.Chave); i < 0 {
			r.SoNoCentral = append(r.SoNoCentral, it.Chave)
		} else {
			r.Divergencias = append(r.Divergencias, difCentral(cfg.efetivo(cfg.Tribunais[i]), it)...)
		}
	}
	for _, t := range cfg.Tribunais {
		if !noCentral[t.Chave] && !EhTecnica(t.Chave) {
			r.SoNoSyncOut = append(r.SoNoSyncOut, t.Chave)
		}
	}
	sort.Strings(r.SoNoCentral)
	sort.Strings(r.SoNoSyncOut)
	return r
}

// AplicarCentral copies the central fields to chave (creating it when missing)
// and records the change with origem "central". Null central fields keep the
// current value.
func (m *Manager) AplicarCentral(chave, motivo, autor string) (*Tribunal, error) {
	if strings.TrimSpace(motivo) == "" {
		return nil, erro(400, "motivo_obrigatorio", "motivo é obrigatório")
	}
	m.cmu.Lock()
	doc := m.cdoc
	m.cmu.Unlock()
	var it *CentralItem
	if doc != nil {
		for i := range doc.Tribunais {
			if doc.Tribunais[i].Chave == chave {
				it = &doc.Tribunais[i]
			}
		}
	}
	if it == nil {
		return nil, erro(404, "chave_desconhecida_no_central", "chave não existe no central: "+chave)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copiaConfig()
	var old *Tribunal
	var rows []state.Historico
	i := indice(next, chave)
	if i < 0 {
		next.Tribunais = append(next.Tribunais, Tribunal{Chave: chave})
		i = len(next.Tribunais) - 1
		rows = append(rows, state.Historico{Chave: chave, Campo: "chave", Depois: "criada"})
	} else {
		o := next.Tribunais[i]
		old = &o
	}
	it.patch().aplicar(&next.Tribunais[i])
	rows = carimbar(append(rows, difCampos(chave, old, &next.Tribunais[i])...), motivo, autor, OrigemCentral, m.now())
	t := next.Tribunais[i]
	if len(rows) == 0 {
		return &t, nil
	}
	if err := m.efetivar(next, "", rows); err != nil {
		return nil, err
	}
	return &t, nil
}
