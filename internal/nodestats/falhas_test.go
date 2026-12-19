package nodestats

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	rows   map[[2]any]Hora
	falha  bool
	apagou []string
}

func newFake() *fakeStore { return &fakeStore{rows: map[[2]any]Hora{}} }

func (s *fakeStore) SaveNodeFalhas(up []Hora, apagar []string, min int64) error {
	if s.falha {
		return errors.New("db")
	}
	for _, h := range apagar {
		for k := range s.rows {
			if k[0] == h {
				delete(s.rows, k)
			}
		}
	}
	for _, b := range up {
		s.rows[[2]any{b.NodeHash, b.Hora}] = b
	}
	for k, b := range s.rows {
		if b.Hora < min {
			delete(s.rows, k)
		}
	}
	return nil
}
func (s *fakeStore) LoadNodeFalhas(min int64) ([]Hora, error) {
	var out []Hora
	for _, b := range s.rows {
		if b.Hora >= min {
			out = append(out, b)
		}
	}
	return out, nil
}

func clock(f *Falhas, t *time.Time) { f.now = func() time.Time { return *t } }

func TestRegistrarEResumo(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 30, 0, 0, time.UTC)
	f := NewFalhas()
	clock(f, &now)
	f.Registrar("a", true, false, "")
	f.Registrar("a", false, false, "dial tcp 1.2.3.4:443: refused\nsegunda linha")
	f.Registrar("a", false, true, "timeout")
	now = now.Add(-3 * time.Hour)
	f.Registrar("a", false, false, "antigo")
	now = now.Add(3 * time.Hour)
	f.Registrar("a", false, false, strings.Repeat("é", 300))
	r := f.Resumo("a", 7)
	if r.FalhasConsecutivas != 7 || r.Falhas24h != 4 || r.Falhas1h != 3 || r.Sucessos24h != 1 {
		t.Fatalf("%+v", r)
	}
	if r.TaxaFalha24h != 0.8 {
		t.Fatal(r.TaxaFalha24h)
	}
	if n := len([]rune(r.UltimoErro)); n != maxErroRunes {
		t.Fatalf("erro não truncado: %d", n)
	}
	if s := limpaErro("dial tcp 1.2.3.4:443: refused\nx"); s != "dial tcp <ip>: refused" {
		t.Fatal(s)
	}
	if got := f.Serie("a"); len(got) != 24 || got[23].Falhas != 3 || got[20].Falhas != 1 {
		t.Fatalf("%+v", got)
	}
	// fora da janela de 24h não entra no resumo
	now = now.Add(25 * time.Hour)
	if r := f.Resumo("a", 0); r.Falhas24h != 0 || r.UltimoErro == "" {
		t.Fatalf("%+v", r)
	}
}

func TestFlushRestoreRetencao(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 30, 0, 0, time.UTC)
	f := NewFalhas()
	clock(f, &now)
	st := newFake()
	f.Registrar("a", false, false, "e")
	now = now.Add(-8 * 24 * time.Hour)
	f.Registrar("a", false, false, "velho") // fora da retenção
	now = now.Add(8 * 24 * time.Hour)
	st.falha = true
	if err := f.Flush(st); err == nil {
		t.Fatal("esperava erro")
	}
	st.falha = false
	if err := f.Flush(st); err != nil { // sujos devolvidos após erro
		t.Fatal(err)
	}
	if len(st.rows) != 1 {
		t.Fatalf("retenção: %v", st.rows)
	}
	g := NewFalhas()
	clock(g, &now)
	if err := g.Load(st); err != nil {
		t.Fatal(err)
	}
	if r := g.Resumo("a", 0); r.Falhas24h != 1 || r.UltimoErro != "e" {
		t.Fatalf("%+v", r)
	}
}

func TestMigrarHerdaHistorico(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 30, 0, 0, time.UTC)
	f := NewFalhas()
	clock(f, &now)
	st := newFake()
	f.Registrar("velho", false, false, "e1")
	f.Registrar("novo", true, false, "")
	if err := f.Flush(st); err != nil {
		t.Fatal(err)
	}
	f.Migrar("velho", "novo")
	if r := f.Resumo("velho", 0); r.Falhas24h != 0 {
		t.Fatal("velho deveria estar vazio")
	}
	if r := f.Resumo("novo", 0); r.Falhas24h != 1 || r.Sucessos24h != 1 || r.UltimoErro != "e1" {
		t.Fatalf("%+v", r)
	}
	if err := f.Flush(st); err != nil {
		t.Fatal(err)
	}
	for k := range st.rows {
		if k[0] == "velho" {
			t.Fatal("linhas do hash velho devem ser apagadas")
		}
	}
	if b := st.rows[[2]any{"novo", horaDe(now)}]; b.Falhas != 1 || b.Sucessos != 1 {
		t.Fatalf("%+v", b)
	}
}
