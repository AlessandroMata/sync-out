package reservas

import (
	"fmt"
	"strconv"
	"strings"
)

// TribunalNome identifica por extenso o tribunal de uma chave "J.TR:SISTEMA".
// Vazio (zero) quando a chave não casa com nenhum tribunal conhecido.
type TribunalNome struct {
	Sigla  string `json:"sigla"`
	Nome   string `json:"nome"`
	UF     string `json:"uf"`
	Estado string `json:"estado"`
}

type ufInfo struct{ sigla, uf, estado string }

// Estaduais na ordem oficial do CNJ (TR 01..27 do segmento 8).
var tjs = [...]ufInfo{
	{"TJAC", "AC", "Acre"}, {"TJAL", "AL", "Alagoas"}, {"TJAP", "AP", "Amapá"}, {"TJAM", "AM", "Amazonas"},
	{"TJBA", "BA", "Bahia"}, {"TJCE", "CE", "Ceará"}, {"TJDFT", "DF", "Distrito Federal"}, {"TJES", "ES", "Espírito Santo"},
	{"TJGO", "GO", "Goiás"}, {"TJMA", "MA", "Maranhão"}, {"TJMT", "MT", "Mato Grosso"}, {"TJMS", "MS", "Mato Grosso do Sul"},
	{"TJMG", "MG", "Minas Gerais"}, {"TJPA", "PA", "Pará"}, {"TJPB", "PB", "Paraíba"}, {"TJPR", "PR", "Paraná"},
	{"TJPE", "PE", "Pernambuco"}, {"TJPI", "PI", "Piauí"}, {"TJRJ", "RJ", "Rio de Janeiro"}, {"TJRN", "RN", "Rio Grande do Norte"},
	{"TJRS", "RS", "Rio Grande do Sul"}, {"TJRO", "RO", "Rondônia"}, {"TJRR", "RR", "Roraima"}, {"TJSC", "SC", "Santa Catarina"},
	{"TJSE", "SE", "Sergipe"}, {"TJSP", "SP", "São Paulo"}, {"TJTO", "TO", "Tocantins"},
}

// TRTs 1..24: UF(s) sede e estado(s) de jurisdição.
var trts = [...]ufInfo{
	{"", "RJ", "Rio de Janeiro"}, {"", "SP", "São Paulo"}, {"", "MG", "Minas Gerais"}, {"", "RS", "Rio Grande do Sul"},
	{"", "BA", "Bahia"}, {"", "PE", "Pernambuco"}, {"", "CE", "Ceará"}, {"", "PA/AP", "Pará e Amapá"},
	{"", "PR", "Paraná"}, {"", "DF/TO", "Distrito Federal e Tocantins"}, {"", "AM/RR", "Amazonas e Roraima"}, {"", "SC", "Santa Catarina"},
	{"", "PB", "Paraíba"}, {"", "RO/AC", "Rondônia e Acre"}, {"", "SP", "São Paulo (interior)"}, {"", "MA", "Maranhão"},
	{"", "ES", "Espírito Santo"}, {"", "GO", "Goiás"}, {"", "AL", "Alagoas"}, {"", "SE", "Sergipe"},
	{"", "RN", "Rio Grande do Norte"}, {"", "PI", "Piauí"}, {"", "MT", "Mato Grosso"}, {"", "MS", "Mato Grosso do Sul"},
}

// TRFs 1..6: UF da sede.
var trfs = [...]string{"DF", "RJ", "SP", "RS", "PE", "MG"}

// NomeTribunal resolve a chave (J.TR[:SISTEMA]) em sigla, nome, UF e estado.
func NomeTribunal(chave string) TribunalNome {
	if EhTecnica(chave) {
		return TribunalNome{Nome: RotuloPonte}
	}
	jtr, _, _ := strings.Cut(chave, ":")
	j, tr, ok := strings.Cut(jtr, ".")
	n, err := strconv.Atoi(tr)
	if !ok || err != nil || n < 1 {
		return TribunalNome{}
	}
	switch {
	case j == "8" && n <= len(tjs):
		t := tjs[n-1]
		return TribunalNome{t.sigla, "Tribunal de Justiça de " + t.estado, t.uf, t.estado}
	case j == "5" && n <= len(trts):
		t := trts[n-1]
		return TribunalNome{fmt.Sprintf("TRT%d", n), fmt.Sprintf("Tribunal Regional do Trabalho da %dª Região", n), t.uf, t.estado}
	case j == "4" && n <= len(trfs):
		return TribunalNome{fmt.Sprintf("TRF%d", n), fmt.Sprintf("Tribunal Regional Federal da %dª Região", n), trfs[n-1], fmt.Sprintf("%dª Região", n)}
	}
	return TribunalNome{}
}
