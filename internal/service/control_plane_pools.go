package service

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/routing"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
)

var rePoolNome = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
var reCor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// PoolResp is a pool with live node counts.
type PoolResp struct {
	ID        int64  `json:"id"`
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Cor       string `json:"cor"`
	Nodes     int    `json:"nodes"`
	NoAr      int    `json:"no_ar"`
	Caiu      int    `json:"caiu"`
}

// validarPool accepts "" (no pool) or an existing pool name.
func (s *ControlPlaneService) validarPool(nome string) error {
	if nome == "" {
		return nil
	}
	if _, err := s.Engine.GetPool(nome); err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return invalidArg("pool: desconhecido: " + nome)
		}
		return internal("load pool", err)
	}
	return nil
}

// poolCounts returns effective-pool node totals and how many are up.
func (s *ControlPlaneService) poolCounts() (total, up map[string]int) {
	total, up = map[string]int{}, map[string]int{}
	s.Pool.Range(func(h node.Hash, e *node.NodeEntry) bool {
		override := ""
		if s.Router != nil {
			override = s.Router.NodePref(h).Pool
		}
		p := s.Pool.NodePool(override, h)
		if p == "" {
			return true
		}
		total[p]++
		if e.IsHealthy() && e.GetEgressIP().IsValid() && !s.Pool.IsNodeDisabled(h) {
			up[p]++
		}
		return true
	})
	return
}

func poolResp(p state.Pool, total, up map[string]int) PoolResp {
	return PoolResp{ID: p.ID, Nome: p.Nome, Descricao: p.Descricao, Cor: p.Cor,
		Nodes: total[p.Nome], NoAr: up[p.Nome], Caiu: total[p.Nome] - up[p.Nome]}
}

// ListPools lists pools ordered by name.
func (s *ControlPlaneService) ListPools() ([]PoolResp, error) {
	ps, err := s.Engine.ListPools()
	if err != nil {
		return nil, internal("list pools", err)
	}
	total, up := s.poolCounts()
	out := make([]PoolResp, 0, len(ps))
	for _, p := range ps {
		out = append(out, poolResp(p, total, up))
	}
	return out, nil
}

// GetPool returns one pool.
func (s *ControlPlaneService) GetPool(nome string) (*PoolResp, error) {
	p, err := s.Engine.GetPool(nome)
	if errors.Is(err, state.ErrNotFound) {
		return nil, notFound("pool not found")
	} else if err != nil {
		return nil, internal("load pool", err)
	}
	total, up := s.poolCounts()
	r := poolResp(p, total, up)
	return &r, nil
}

// CreatePool creates a pool; nome is immutable and unique.
func (s *ControlPlaneService) CreatePool(body json.RawMessage) (*PoolResp, error) {
	var req struct {
		Nome      string `json:"nome"`
		Descricao string `json:"descricao"`
		Cor       string `json:"cor"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, invalidArg("invalid JSON body")
	}
	if !rePoolNome.MatchString(req.Nome) {
		return nil, invalidArg("nome: use 1-32 caracteres [a-z0-9_-], começando por letra ou número")
	}
	if req.Cor != "" && !reCor.MatchString(req.Cor) {
		return nil, invalidArg("cor: use #RRGGBB")
	}
	p, err := s.Engine.CreatePool(state.Pool{Nome: req.Nome, Descricao: req.Descricao, Cor: req.Cor})
	if errors.Is(err, state.ErrConflict) {
		return nil, conflict("pool já existe: " + req.Nome)
	} else if err != nil {
		return nil, internal("create pool", err)
	}
	return &PoolResp{ID: p.ID, Nome: p.Nome, Descricao: p.Descricao, Cor: p.Cor}, nil
}

// UpdatePool patches descricao/cor.
func (s *ControlPlaneService) UpdatePool(nome string, patchJSON json.RawMessage) (*PoolResp, error) {
	cur, err := s.Engine.GetPool(nome)
	if errors.Is(err, state.ErrNotFound) {
		return nil, notFound("pool not found")
	} else if err != nil {
		return nil, internal("load pool", err)
	}
	patch, perr := parseMergePatch(patchJSON)
	if perr != nil {
		return nil, perr
	}
	if verr := patch.validateFields(map[string]bool{"descricao": true, "cor": true}, func(f string) string { return "unknown field: " + f }); verr != nil {
		return nil, verr
	}
	if v, ok, e := patch.optionalString("descricao"); e != nil {
		return nil, e
	} else if ok {
		cur.Descricao = v
	}
	if v, ok, e := patch.optionalString("cor"); e != nil {
		return nil, e
	} else if ok {
		if v != "" && !reCor.MatchString(v) {
			return nil, invalidArg("cor: use #RRGGBB")
		}
		cur.Cor = v
	}
	if err := s.Engine.UpdatePool(cur); err != nil {
		return nil, internal("update pool", err)
	}
	return s.GetPool(nome)
}

// DeletePool removes a pool. With nodes assigned it fails with CONFLICT unless
// forcar, which un-assigns them.
func (s *ControlPlaneService) DeletePool(nome string, forcar bool) error {
	if _, err := s.Engine.GetPool(nome); errors.Is(err, state.ErrNotFound) {
		return notFound("pool not found")
	} else if err != nil {
		return internal("load pool", err)
	}
	total, _ := s.poolCounts()
	if total[nome] > 0 && !forcar {
		return conflict("pool tem nodes; use ?forcar=1 para desassociar")
	}
	if err := s.Engine.DeletePool(nome); err != nil {
		return internal("delete pool", err)
	}
	// Mirror the cleared references in memory.
	var hs []node.Hash
	s.Router.RangeNodePref(func(h node.Hash, p routing.NodePref) bool {
		if p.Pool == nome {
			hs = append(hs, h)
		}
		return true
	})
	for _, h := range hs {
		p := s.Router.NodePref(h)
		p.Pool = ""
		s.Router.SetNodePref(h, p)
	}
	s.SubMgr.Range(func(_ string, sub *subscription.Subscription) bool {
		if sub.Pool() == nome {
			sub.SetPool("")
		}
		return true
	})
	return nil
}

// SetPoolNodes assigns (or, with nome == "" semantics via remover) a batch of
// nodes to a pool. Unknown hashes fail the whole call before any change.
func (s *ControlPlaneService) SetPoolNodes(nome string, hashes []string, remover bool) (int, error) {
	if _, err := s.Engine.GetPool(nome); errors.Is(err, state.ErrNotFound) {
		return 0, notFound("pool not found")
	} else if err != nil {
		return 0, internal("load pool", err)
	}
	hs := make([]node.Hash, 0, len(hashes))
	for _, str := range hashes {
		h, err := node.ParseHex(str)
		if err != nil {
			return 0, invalidArg("hashes: formato inválido: " + str)
		}
		if _, ok := s.Pool.GetEntry(h); !ok {
			return 0, notFound("node not found: " + str)
		}
		hs = append(hs, h)
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i].Hex() < hs[j].Hex() })
	n := 0
	for _, h := range hs {
		pref := s.Router.NodePref(h)
		switch {
		case remover && pref.Pool != nome:
			continue
		case !remover && pref.Pool == nome:
			continue
		case remover:
			pref.Pool = ""
		default:
			pref.Pool = nome
		}
		if err := s.Engine.UpsertNodeRouting(state.NodeRouting{NodeHash: h.Hex(), Priority: pref.Priority, Weight: pref.Weight, Tipo: pref.Tipo, Pool: pref.Pool}); err != nil {
			return n, internal("persist node routing", err)
		}
		s.Router.SetNodePref(h, pref)
		n++
	}
	return n, nil
}
