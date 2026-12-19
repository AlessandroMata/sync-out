package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
)

const (
	tsUserName       = "residencial"
	tsTagResidencial = "tag:residencial"
	tsQuem           = "admin"
	// tsScriptURL é o script público usado no comando de instalação por curl.
	tsScriptURL = "https://raw.githubusercontent.com/AlessandroMata/sync-out/master/scripts/node-residencial.sh"
)

var (
	tsTagRe       = regexp.MustCompile(`^tag:[a-z0-9][a-z0-9-]*$`)
	tsNomeRe      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,40}[a-z0-9])?$`)
	tsIDRe        = regexp.MustCompile(`^[0-9]{1,18}$`)
	tsAuthIDRe    = regexp.MustCompile(`^[A-Za-z0-9_:-]{8,128}$`)
	tsShellRe     = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	headscaleHTTP = &http.Client{Timeout: 10 * time.Second}
)

// hsID aceita id numérico ou string (o gRPC-gateway serializa uint64 como string).
type hsID string

func (i *hsID) UnmarshalJSON(b []byte) error {
	v := strings.Trim(string(b), `"`)
	if v == "null" {
		v = ""
	}
	*i = hsID(v)
	return nil
}

// hsDo chama a API REST do Headscale (Bearer) e decodifica a resposta em out.
func (s *ControlPlaneService) hsDo(ctx context.Context, method, path string, in, out any) error {
	if s.EnvCfg == nil || s.EnvCfg.HeadscaleURL == "" {
		return invalidArg("headscale não configurado (RESIN_HEADSCALE_URL)")
	}
	var rd io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return internal("headscale request", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.EnvCfg.HeadscaleURL+path, rd)
	if err != nil {
		return internal("headscale request", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.EnvCfg.HeadscaleAPIKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := headscaleHTTP.Do(req)
	if err != nil {
		return internal("headscale request", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		switch resp.StatusCode {
		case http.StatusNotFound:
			return notFound("não encontrado no Headscale")
		case http.StatusBadRequest:
			return invalidArg("Headscale recusou: " + strings.TrimSpace(string(msg)))
		}
		return internal("headscale request", fmt.Errorf("status %d: %s", resp.StatusCode, msg))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return internal("headscale decode", err)
	}
	return nil
}

// tsUserID garante o user "residencial" no Headscale e devolve o id.
func (s *ControlPlaneService) tsUserID(ctx context.Context) (string, error) {
	s.tsMu.Lock()
	defer s.tsMu.Unlock()
	if s.tsUser != "" {
		return s.tsUser, nil
	}
	var l struct {
		Users []struct {
			ID   hsID   `json:"id"`
			Name string `json:"name"`
		} `json:"users"`
	}
	if err := s.hsDo(ctx, http.MethodGet, "/api/v1/user?name="+tsUserName, nil, &l); err != nil {
		return "", err
	}
	for _, u := range l.Users {
		if u.Name == tsUserName && u.ID != "" {
			s.tsUser = string(u.ID)
			return s.tsUser, nil
		}
	}
	var c struct {
		User struct {
			ID hsID `json:"id"`
		} `json:"user"`
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/user", map[string]string{"name": tsUserName}, &c); err != nil {
		return "", err
	}
	if c.User.ID == "" {
		return "", internal("headscale user", fmt.Errorf("resposta sem id"))
	}
	s.tsUser = string(c.User.ID)
	return s.tsUser, nil
}

func (s *ControlPlaneService) tsHist(acao, maquina, motivo string) {
	if s.Engine == nil {
		return
	}
	h := state.TailscaleHistorico{Quem: tsQuem, Quando: time.Now().Unix(), Acao: acao, Maquina: maquina, Motivo: motivo}
	if err := s.Engine.AddTailscaleHistorico(h); err != nil {
		log.Printf("tailscale histórico: %v", err)
	}
}

// HistoricoTailscale lista as ações mais recentes primeiro.
func (s *ControlPlaneService) HistoricoTailscale(limite int) ([]state.TailscaleHistorico, error) {
	if s.Engine == nil {
		return []state.TailscaleHistorico{}, nil
	}
	if limite <= 0 || limite > 500 {
		limite = 200
	}
	h, err := s.Engine.ListTailscaleHistorico(limite)
	if err != nil {
		return nil, internal("histórico", err)
	}
	return h, nil
}

// ---------------------------------------------------------------- chaves

type hsPreAuthKey struct {
	ID         hsID     `json:"id"`
	Key        string   `json:"key"`
	Reusable   bool     `json:"reusable"`
	Ephemeral  bool     `json:"ephemeral"`
	Used       bool     `json:"used"`
	Expiration string   `json:"expiration"`
	CreatedAt  string   `json:"createdAt"`
	ACLTags    []string `json:"aclTags"`
}

// TailscaleChave é a visão da chave no painel: nunca traz a chave inteira.
type TailscaleChave struct {
	ID           string   `json:"id"`
	Prefixo      string   `json:"prefixo"`
	Reutilizavel bool     `json:"reutilizavel"`
	Efemera      bool     `json:"efemera"`
	Usada        bool     `json:"usada"`
	Status       string   `json:"status"` // ativa | usada | expirada
	ExpiraEm     string   `json:"expira_em"`
	CriadaEm     string   `json:"criada_em"`
	Tags         []string `json:"tags"`
	Descricao    string   `json:"descricao"`
	CriadoPor    string   `json:"criado_por"`
	Node         string   `json:"node,omitempty"`
}

func (k hsPreAuthKey) status(now time.Time) string {
	if k.Used && !k.Reusable {
		return "usada"
	}
	if t, err := time.Parse(time.RFC3339, k.Expiration); err == nil && now.After(t) {
		return "expirada"
	}
	return "ativa"
}

func (k hsPreAuthKey) view(loc map[string]state.TailscaleChave, now time.Time) TailscaleChave {
	p := k.Key
	if !strings.Contains(p, "***") && len(p) > 24 { // defesa: nunca devolver a chave inteira
		p = p[:24] + "***"
	}
	l := loc[string(k.ID)]
	tags := k.ACLTags
	if tags == nil {
		tags = []string{}
	}
	return TailscaleChave{
		ID: string(k.ID), Prefixo: p, Reutilizavel: k.Reusable, Efemera: k.Ephemeral, Usada: k.Used,
		Status: k.status(now), ExpiraEm: k.Expiration, CriadaEm: k.CreatedAt, Tags: tags,
		Descricao: l.Descricao, CriadoPor: l.CriadoPor, Node: l.NomeNode,
	}
}

func (s *ControlPlaneService) hsKeys(ctx context.Context) ([]hsPreAuthKey, error) {
	var l struct {
		Keys []hsPreAuthKey `json:"preAuthKeys"`
	}
	if err := s.hsDo(ctx, http.MethodGet, "/api/v1/preauthkey", nil, &l); err != nil {
		return nil, err
	}
	return l.Keys, nil
}

func (s *ControlPlaneService) chavesLocais() map[string]state.TailscaleChave {
	if s.Engine == nil {
		return map[string]state.TailscaleChave{}
	}
	m, err := s.Engine.ListTailscaleChaves()
	if err != nil {
		log.Printf("tailscale chaves locais: %v", err)
		return map[string]state.TailscaleChave{}
	}
	return m
}

// ListarChavesTailscale lista as chaves de convite (sem a chave inteira).
func (s *ControlPlaneService) ListarChavesTailscale(ctx context.Context) ([]TailscaleChave, error) {
	ks, err := s.hsKeys(ctx)
	if err != nil {
		return nil, err
	}
	loc, now := s.chavesLocais(), time.Now()
	out := make([]TailscaleChave, 0, len(ks))
	for _, k := range ks {
		out = append(out, k.view(loc, now))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CriadaEm > out[j].CriadaEm })
	return out, nil
}

type CriarChaveReq struct {
	Descricao     string   `json:"descricao"`
	Reutilizavel  bool     `json:"reutilizavel"`
	Efemera       bool     `json:"efemera"`
	ValidadeHoras int      `json:"validade_horas"`
	Tags          []string `json:"tags"`
}

// CriarChaveResp traz a chave inteira: só existe nesta resposta.
type CriarChaveResp struct {
	TailscaleChave
	Chave   string `json:"chave"`
	Comando string `json:"comando"`
}

func shqIf(s string) string {
	if tsShellRe.MatchString(s) {
		return s
	}
	return shq(s)
}

func (s *ControlPlaneService) criarChaveHS(ctx context.Context, req CriarChaveReq, nomeNode string) (TailscaleChave, string, error) {
	if req.ValidadeHoras == 0 {
		req.ValidadeHoras = 24
	}
	if req.ValidadeHoras < 1 || req.ValidadeHoras > 720 {
		return TailscaleChave{}, "", invalidArg("validade_horas deve estar entre 1 e 720")
	}
	if len(req.Tags) == 0 {
		req.Tags = []string{tsTagResidencial}
	}
	for _, t := range req.Tags {
		if !tsTagRe.MatchString(t) {
			return TailscaleChave{}, "", invalidArg("tag inválida: " + t)
		}
	}
	uid, err := s.tsUserID(ctx)
	if err != nil {
		return TailscaleChave{}, "", err
	}
	var resp struct {
		Key hsPreAuthKey `json:"preAuthKey"`
	}
	err = s.hsDo(ctx, http.MethodPost, "/api/v1/preauthkey", map[string]any{
		"user": uid, "reusable": req.Reutilizavel, "ephemeral": req.Efemera,
		"expiration": time.Now().Add(time.Duration(req.ValidadeHoras) * time.Hour).UTC().Format(time.RFC3339),
		"aclTags":    req.Tags,
	}, &resp)
	if err != nil {
		return TailscaleChave{}, "", err
	}
	if resp.Key.ID == "" || resp.Key.Key == "" {
		return TailscaleChave{}, "", internal("headscale preauthkey", fmt.Errorf("resposta sem chave"))
	}
	loc := state.TailscaleChave{
		ID: string(resp.Key.ID), Descricao: strings.TrimSpace(req.Descricao), CriadoPor: tsQuem,
		CriadoEm: time.Now().Unix(), NomeNode: nomeNode, AutoSaida: nomeNode != "",
	}
	if s.Engine != nil {
		if err := s.Engine.SaveTailscaleChave(loc); err != nil {
			return TailscaleChave{}, "", internal("salvar chave", err)
		}
	}
	v := resp.Key.view(map[string]state.TailscaleChave{loc.ID: loc}, time.Now())
	return v, resp.Key.Key, nil
}

// CriarChaveTailscale gera uma chave de convite; a chave inteira volta só aqui.
func (s *ControlPlaneService) CriarChaveTailscale(ctx context.Context, req CriarChaveReq) (CriarChaveResp, error) {
	v, chave, err := s.criarChaveHS(ctx, req, "")
	if err != nil {
		return CriarChaveResp{}, err
	}
	s.tsHist("criar_chave", "", fmt.Sprintf("chave %s: %s", v.ID, v.Descricao))
	return CriarChaveResp{TailscaleChave: v, Chave: chave,
		Comando: "curl -fsSL " + tsScriptURL + " | sudo bash -s -- " + shqIf(chave)}, nil
}

// ExpirarChaveTailscale revoga uma chave.
func (s *ControlPlaneService) ExpirarChaveTailscale(ctx context.Context, id string) error {
	if !tsIDRe.MatchString(id) {
		return invalidArg("id inválido")
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/preauthkey/expire", map[string]string{"id": id}, nil); err != nil {
		return err
	}
	s.tsMu.Lock()
	delete(s.tsInstaladores, id)
	s.tsMu.Unlock()
	s.tsHist("expirar_chave", "", "chave "+id)
	return nil
}

// ---------------------------------------------------------------- aprovar

func parseAuthID(raw string) (string, error) {
	f := strings.Fields(raw)
	if len(f) == 0 {
		return "", invalidArg("cole a URL ou o código que a máquina mostrou")
	}
	s := f[len(f)-1]
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimRight(s, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if !tsAuthIDRe.MatchString(s) {
		return "", invalidArg("código inválido: use a URL .../register/<código> ou só o código")
	}
	return s, nil
}

// AprovarMaquinaTailscale registra uma máquina pendente no user residencial com a tag.
// O Headscale 0.29 não lista pendentes: a aprovação é por código colado.
func (s *ControlPlaneService) AprovarMaquinaTailscale(ctx context.Context, chaveMaquina, descricao string) (TailscaleMachine, error) {
	id, err := parseAuthID(chaveMaquina)
	if err != nil {
		return TailscaleMachine{}, err
	}
	if _, err := s.tsUserID(ctx); err != nil {
		return TailscaleMachine{}, err
	}
	var r struct {
		Node headscaleNode `json:"node"`
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/auth/register", map[string]string{"user": tsUserName, "authId": id}, &r); err != nil {
		return TailscaleMachine{}, err
	}
	if r.Node.ID != "" {
		if err := s.hsDo(ctx, http.MethodPost, "/api/v1/node/"+string(r.Node.ID)+"/tags", map[string]any{"tags": []string{tsTagResidencial}}, nil); err != nil {
			return TailscaleMachine{}, err
		}
	}
	m, _ := r.Node.machine()
	m.Tags = []string{tsTagResidencial}
	s.tsHist("aprovar", m.Nome, strings.TrimSpace(descricao))
	return m, nil
}

// ---------------------------------------------------------------- gerência

func (s *ControlPlaneService) maquinaPorID(ctx context.Context, id string) (TailscaleMachine, []TailscaleMachine, error) {
	if !tsIDRe.MatchString(id) {
		return TailscaleMachine{}, nil, invalidArg("id inválido")
	}
	ms, err := s.headscaleNodes(ctx)
	if err != nil {
		return TailscaleMachine{}, nil, err
	}
	for _, m := range ms {
		if m.ID == id {
			return m, ms, nil
		}
	}
	return TailscaleMachine{}, nil, notFound("máquina não encontrada")
}

func (s *ControlPlaneService) temSaida(nome string) bool {
	s.tailscaleMu.Lock()
	defer s.tailscaleMu.Unlock()
	return s.tailscaleSubs()[nome] != nil
}

// desligarSaida tira a máquina das saídas antes de expirar/remover.
func (s *ControlPlaneService) desligarSaida(ctx context.Context, nome string) error {
	if !s.temSaida(nome) {
		return nil
	}
	if err := s.SetTailscaleMachineEgress(ctx, nome, false); err != nil {
		return err
	}
	s.tsHist("saida_off", nome, "saída desligada antes da ação na máquina")
	return nil
}

func (s *ControlPlaneService) RenomearMaquinaTailscale(ctx context.Context, id, novo string) error {
	novo = strings.TrimSpace(novo)
	if !tsNomeRe.MatchString(novo) {
		return invalidArg("nome inválido: use letras minúsculas, números e hífen")
	}
	m, todas, err := s.maquinaPorID(ctx, id)
	if err != nil {
		return err
	}
	for _, o := range todas {
		if o.ID != id && o.Nome == novo {
			return conflict("já existe uma máquina com esse nome")
		}
	}
	tinha := s.temSaida(m.Nome)
	if tinha {
		if err := s.SetTailscaleMachineEgress(ctx, m.Nome, false); err != nil {
			return err
		}
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/node/"+id+"/rename/"+novo, nil, nil); err != nil {
		return err
	}
	if tinha {
		if err := s.SetTailscaleMachineEgress(ctx, novo, true); err != nil {
			log.Printf("tailscale: religar saída %s: %v", novo, err)
		}
	}
	s.tsHist("renomear", novo, "antes: "+m.Nome)
	return nil
}

func (s *ControlPlaneService) ExpirarMaquinaTailscale(ctx context.Context, id, motivo string) error {
	m, _, err := s.maquinaPorID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.desligarSaida(ctx, m.Nome); err != nil {
		return err
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/node/"+id+"/expire", nil, nil); err != nil {
		return err
	}
	s.tsHist("expirar", m.Nome, strings.TrimSpace(motivo))
	return nil
}

func (s *ControlPlaneService) RemoverMaquinaTailscale(ctx context.Context, id, motivo string) error {
	motivo = strings.TrimSpace(motivo)
	if motivo == "" {
		return invalidArg("motivo é obrigatório")
	}
	m, _, err := s.maquinaPorID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.desligarSaida(ctx, m.Nome); err != nil {
		return err
	}
	if err := s.hsDo(ctx, http.MethodDelete, "/api/v1/node/"+id, nil, nil); err != nil {
		return err
	}
	s.tsHist("remover", m.Nome, motivo)
	return nil
}

func (s *ControlPlaneService) TagsMaquinaTailscale(ctx context.Context, id string, tags []string) error {
	if len(tags) == 0 {
		return invalidArg("informe ao menos uma tag")
	}
	for _, t := range tags {
		if !tsTagRe.MatchString(t) {
			return invalidArg("tag inválida: " + t)
		}
	}
	m, _, err := s.maquinaPorID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.hsDo(ctx, http.MethodPost, "/api/v1/node/"+id+"/tags", map[string]any{"tags": tags}, nil); err != nil {
		return err
	}
	s.tsHist("tags", m.Nome, strings.Join(tags, ","))
	return nil
}

// autoSaidaLocked liga a saída das máquinas que entraram com chave de instalador
// (chamado com tailscaleMu preso). Só age uma vez por chave.
func (s *ControlPlaneService) autoSaidaLocked(ms []TailscaleMachine, subs map[string]*subscription.Subscription) {
	if s.Engine == nil {
		return
	}
	locais, err := s.Engine.ListTailscaleChaves()
	if err != nil {
		log.Printf("tailscale auto saída: %v", err)
		return
	}
	for _, m := range ms {
		if !m.Online {
			continue
		}
		c, ok := locais[m.ChaveID]
		if !ok || m.ChaveID == "" {
			ok = false
			for _, l := range locais {
				if l.AutoSaida && l.NomeNode == m.Nome {
					c, ok = l, true
				}
			}
		}
		if !ok || !c.AutoSaida {
			continue
		}
		if subs[m.Nome] == nil {
			if err := s.applyTailscaleMachine(m, nil); err != nil {
				log.Printf("tailscale auto saída %s: %v", m.Nome, err)
				continue
			}
			s.tsHist("auto_saida", m.Nome, "saída ligada ao entrar com a chave do instalador")
		}
		if err := s.Engine.ClearTailscaleAutoSaida(c.ID); err != nil {
			log.Printf("tailscale auto saída %s: %v", m.Nome, err)
		}
	}
}
