package reservas_test

import (
	"fmt"
	"testing"

	"github.com/Resinat/Resin/internal/reservas"
)

func TestNomeTribunalTodasAsUFs(t *testing.T) {
	tjs := []struct{ sigla, uf, estado string }{
		{"TJAC", "AC", "Acre"}, {"TJAL", "AL", "Alagoas"}, {"TJAP", "AP", "Amapá"}, {"TJAM", "AM", "Amazonas"},
		{"TJBA", "BA", "Bahia"}, {"TJCE", "CE", "Ceará"}, {"TJDFT", "DF", "Distrito Federal"}, {"TJES", "ES", "Espírito Santo"},
		{"TJGO", "GO", "Goiás"}, {"TJMA", "MA", "Maranhão"}, {"TJMT", "MT", "Mato Grosso"}, {"TJMS", "MS", "Mato Grosso do Sul"},
		{"TJMG", "MG", "Minas Gerais"}, {"TJPA", "PA", "Pará"}, {"TJPB", "PB", "Paraíba"}, {"TJPR", "PR", "Paraná"},
		{"TJPE", "PE", "Pernambuco"}, {"TJPI", "PI", "Piauí"}, {"TJRJ", "RJ", "Rio de Janeiro"}, {"TJRN", "RN", "Rio Grande do Norte"},
		{"TJRS", "RS", "Rio Grande do Sul"}, {"TJRO", "RO", "Rondônia"}, {"TJRR", "RR", "Roraima"}, {"TJSC", "SC", "Santa Catarina"},
		{"TJSE", "SE", "Sergipe"}, {"TJSP", "SP", "São Paulo"}, {"TJTO", "TO", "Tocantins"},
	}
	ufs := map[string]bool{}
	for i, w := range tjs {
		got := reservas.NomeTribunal(fmt.Sprintf("8.%02d:PJE", i+1))
		if got.Sigla != w.sigla || got.UF != w.uf || got.Estado != w.estado || got.Nome != "Tribunal de Justiça de "+w.estado {
			t.Fatalf("8.%02d: %+v, want %+v", i+1, got, w)
		}
		ufs[got.UF] = true
	}
	if len(ufs) != 27 {
		t.Fatalf("UFs distintas = %d, want 27", len(ufs))
	}
	if g := reservas.NomeTribunal("8.28:X"); g != (reservas.TribunalNome{}) {
		t.Fatalf("8.28 deveria ser desconhecido: %+v", g)
	}
}

func TestNomeTribunalTRTsTRFsEPonte(t *testing.T) {
	for n := 1; n <= 24; n++ {
		g := reservas.NomeTribunal(fmt.Sprintf("5.%02d:EPROC", n))
		if g.Sigla != fmt.Sprintf("TRT%d", n) || g.UF == "" || g.Estado == "" || g.Nome == "" {
			t.Fatalf("5.%02d: %+v", n, g)
		}
	}
	if g := reservas.NomeTribunal("5.08:PJE"); g.UF != "PA/AP" || g.Estado != "Pará e Amapá" {
		t.Fatalf("TRT8: %+v", g)
	}
	if g := reservas.NomeTribunal("5.25:PJE"); g.Sigla != "" {
		t.Fatalf("5.25: %+v", g)
	}
	ufs := []string{"DF", "RJ", "SP", "RS", "PE", "MG"}
	for n := 1; n <= 6; n++ {
		g := reservas.NomeTribunal(fmt.Sprintf("4.%02d:EPROC", n))
		if g.Sigla != fmt.Sprintf("TRF%d", n) || g.UF != ufs[n-1] || g.Estado != fmt.Sprintf("%dª Região", n) {
			t.Fatalf("4.%02d: %+v", n, g)
		}
	}
	if g := reservas.NomeTribunal("4.07:EPROC"); g.Sigla != "" {
		t.Fatalf("4.07: %+v", g)
	}
	if g := reservas.NomeTribunal("0.00:PONTE_ISP"); g.Nome != reservas.RotuloPonte || g.Sigla != "" {
		t.Fatalf("ponte: %+v", g)
	}
	if g := reservas.NomeTribunal("lixo"); g != (reservas.TribunalNome{}) {
		t.Fatalf("lixo: %+v", g)
	}
}
