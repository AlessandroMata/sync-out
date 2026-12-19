// Package reservas implements court ("tribunal") limits, per-account egress
// reservations and (node, chave) blocks on top of the node pool.
package reservas

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"sort"

	"github.com/Resinat/Resin/internal/model"
	"gopkg.in/yaml.v3"
)

// Limites are the per-chave limits (also used for the "padrao" block).
// teto_diario_por_ip = 0 means "no daily cap".
type Limites struct {
	VagasPorIP      int `yaml:"vagas_por_ip" json:"vagas_por_ip"`
	TetoDiarioPorIP int `yaml:"teto_diario_por_ip" json:"teto_diario_por_ip"`
	DescansoMinutos int `yaml:"descanso_minutos" json:"descanso_minutos"`
	IntervaloS      float64 `yaml:"intervalo_s" json:"intervalo_s"`
}

// Saidas restricts which nodes a chave may use.
type Saidas struct {
	PrioridadeMax *int `yaml:"prioridade_max,omitempty" json:"prioridade_max,omitempty"`
}

// Tribunal is one chave entry; omitted limits inherit from padrao.
// Ativo omitted = true.
type Tribunal struct {
	Chave           string   `yaml:"chave" json:"chave"`
	Rotulo          string   `yaml:"rotulo" json:"rotulo"`
	Hosts           []string `yaml:"hosts,omitempty" json:"hosts"`
	VagasPorIP      *int     `yaml:"vagas_por_ip,omitempty" json:"vagas_por_ip,omitempty"`
	TetoDiarioPorIP *int     `yaml:"teto_diario_por_ip,omitempty" json:"teto_diario_por_ip,omitempty"`
	DescansoMinutos *int     `yaml:"descanso_minutos,omitempty" json:"descanso_minutos,omitempty"`
	IntervaloS      *float64 `yaml:"intervalo_s,omitempty" json:"intervalo_s,omitempty"`
	Saidas          *Saidas  `yaml:"saidas,omitempty" json:"saidas,omitempty"`
	TiposAceitos    []string `yaml:"tipos_aceitos,omitempty" json:"tipos_aceitos"`
	PoolsAceitos    []string `yaml:"pools_aceitos,omitempty" json:"pools_aceitos"`
	Ativo           *bool    `yaml:"ativo,omitempty" json:"ativo,omitempty"`
}

// Config is the YAML document. Motivo (optional) is the deploy reason recorded
// in the history of the PUT that carries it.
type Config struct {
	Padrao    Limites    `yaml:"padrao"`
	Tribunais []Tribunal `yaml:"tribunais"`
	Motivo    string     `yaml:"motivo,omitempty"`
}

// Efetivo is a tribunal with inherited limits resolved.
type Efetivo struct {
	Ativo         bool
	Chave         string
	Rotulo        string
	Hosts         []string
	Limites       Limites
	PrioridadeMax *int
	TiposAceitos  []string // vazio = qualquer tipo
	PoolsAceitos  []string // vazio = qualquer pool (inclusive sem pool)
}

// DefaultLimites are the built-in "padrao" values.
// Limites de intervalo_s (segundos, decimal).
const (
	IntervaloMin = 0.2
	IntervaloMax = 60.0
)

var DefaultLimites = Limites{VagasPorIP: 1, TetoDiarioPorIP: 500, DescansoMinutos: 15, IntervaloS: 5}

var (
	reChave = regexp.MustCompile(`^\d\.\d\d:[A-Z0-9_]+$`)
	rePoolNome = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	reHost  = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// ParseConfig decodes and validates a YAML document. An empty document yields
// the defaults.
func ParseConfig(src []byte) (Config, error) {
	cfg := Config{Padrao: DefaultLimites}
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("yaml: %w", err)
	}
	return cfg, cfg.validate()
}

func checkLimites(prefix string, l Limites) error {
	switch {
	case l.VagasPorIP < 1:
		return fmt.Errorf("%svagas_por_ip: deve ser >= 1", prefix)
	case l.TetoDiarioPorIP < 0:
		return fmt.Errorf("%steto_diario_por_ip: deve ser >= 0", prefix)
	case l.DescansoMinutos < 0:
		return fmt.Errorf("%sdescanso_minutos: deve ser >= 0", prefix)
	case l.IntervaloS != 0 && !(l.IntervaloS >= IntervaloMin && l.IntervaloS <= IntervaloMax):
		return fmt.Errorf("%sintervalo_s: deve ser 0 ou entre %g e %g", prefix, IntervaloMin, IntervaloMax)
	}
	return nil
}

func (c Config) validate() error {
	if err := checkLimites("padrao.", c.Padrao); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, t := range c.Tribunais {
		p := fmt.Sprintf("tribunais[%d].", i)
		if !reChave.MatchString(t.Chave) {
			return fmt.Errorf("%schave %q: formato esperado <J.TR>:<SISTEMA> (ex.: 8.05:PJE)", p, t.Chave)
		}
		if seen[t.Chave] {
			return fmt.Errorf("%schave %q duplicada", p, t.Chave)
		}
		seen[t.Chave] = true
		for _, h := range t.Hosts {
			if !reHost.MatchString(h) {
				return fmt.Errorf("%shosts: %q inválido (use dominio.tld ou *.dominio.tld)", p, h)
			}
		}
		if t.Saidas != nil && t.Saidas.PrioridadeMax != nil && *t.Saidas.PrioridadeMax < 0 {
			return fmt.Errorf("%ssaidas.prioridade_max: deve ser >= 0", p)
		}
		for _, ta := range t.TiposAceitos {
			if !model.TipoValido(ta) {
				return fmt.Errorf("%stipos_aceitos: %q inválido (use vpn, datacenter, residencial ou isp)", p, ta)
			}
		}
		for _, pa := range t.PoolsAceitos {
			if !rePoolNome.MatchString(pa) {
				return fmt.Errorf("%spools_aceitos: %q inválido (use [a-z0-9_-], até 32 caracteres)", p, pa)
			}
		}
		if err := checkLimites(p, c.efetivo(t).Limites); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) efetivo(t Tribunal) Efetivo {
	l := c.Padrao
	if t.VagasPorIP != nil {
		l.VagasPorIP = *t.VagasPorIP
	}
	if t.TetoDiarioPorIP != nil {
		l.TetoDiarioPorIP = *t.TetoDiarioPorIP
	}
	if t.DescansoMinutos != nil {
		l.DescansoMinutos = *t.DescansoMinutos
	}
	if t.IntervaloS != nil {
		l.IntervaloS = *t.IntervaloS
	}
	e := Efetivo{Ativo: t.Ativo == nil || *t.Ativo, Chave: t.Chave, Rotulo: t.Rotulo, Hosts: t.Hosts, Limites: l, TiposAceitos: t.TiposAceitos, PoolsAceitos: t.PoolsAceitos}
	if t.Saidas != nil {
		e.PrioridadeMax = t.Saidas.PrioridadeMax
	}
	return e
}

// aceitaTipo reports whether a node of type t may serve this tribunal.
func (e Efetivo) aceitaTipo(t string) bool {
	return len(e.TiposAceitos) == 0 || slices.Contains(e.TiposAceitos, t)
}

// aceitaPool reports whether a node of pool p ("" = sem pool) may serve this tribunal.
func (e Efetivo) aceitaPool(p string) bool {
	return len(e.PoolsAceitos) == 0 || slices.Contains(e.PoolsAceitos, p)
}

// aceita reports whether a node of type t and pool p may serve this tribunal.
func (e Efetivo) aceita(t, p string) bool { return e.aceitaTipo(t) && e.aceitaPool(p) }

// Efetivos returns all tribunais with resolved limits, in document order.
func (c Config) Efetivos() []Efetivo {
	out := make([]Efetivo, 0, len(c.Tribunais))
	for _, t := range c.Tribunais {
		out = append(out, c.efetivo(t))
	}
	return out
}

// Diff is the difference between two configs.
type Diff struct {
	Adicionados    []string `json:"adicionados"`
	Removidos      []string `json:"removidos"`
	Alterados      []string `json:"alterados"`
	PadraoAlterado bool     `json:"padrao_alterado"`
	Aplicado       bool     `json:"aplicado"`
}

// DiffConfig compares by chave.
func DiffConfig(old, next Config) Diff {
	d := Diff{Adicionados: []string{}, Removidos: []string{}, Alterados: []string{}, PadraoAlterado: old.Padrao != next.Padrao}
	om := map[string]Tribunal{}
	for _, t := range old.Tribunais {
		om[t.Chave] = t
	}
	nm := map[string]bool{}
	for _, t := range next.Tribunais {
		nm[t.Chave] = true
		o, ok := om[t.Chave]
		switch {
		case !ok:
			d.Adicionados = append(d.Adicionados, t.Chave)
		case !reflect.DeepEqual(o, t):
			d.Alterados = append(d.Alterados, t.Chave)
		}
	}
	for _, t := range old.Tribunais {
		if !nm[t.Chave] {
			d.Removidos = append(d.Removidos, t.Chave)
		}
	}
	sort.Strings(d.Adicionados)
	sort.Strings(d.Removidos)
	sort.Strings(d.Alterados)
	return d
}
