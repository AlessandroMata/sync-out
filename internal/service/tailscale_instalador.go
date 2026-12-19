package service

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Resinat/Resin/scripts"
)

const tsHSHost = "hs.originworks.com.br"

// tsInstalador guarda em memória a chave inteira do instalador; nada vai para o disco.
type tsInstalador struct {
	Nome   string
	Chave  string
	Expira time.Time
}

// InstaladorInfo é o progresso de um node adicionado pelo painel.
type InstaladorInfo struct {
	ID        string `json:"id"`
	Nome      string `json:"nome"`
	Estado    string `json:"estado"` // aguardando_instalacao | conectado | saida_no_ar | expirado
	IP        string `json:"ip,omitempty"`
	IPPublico string `json:"ip_publico,omitempty"`
	ExpiraEm  string `json:"expira_em"`
	CriadoEm  int64  `json:"criado_em"`
	Baixavel  bool   `json:"baixavel"`
}

// ---------------------------------------------------------------- escape e zip

const tsURLPublica = "https://sync-out.originworks.com.br"

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// envVal tira quebras de linha: um valor nunca vira outra linha do .env.
func envVal(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }

// renderEnv é a única coisa gerada por node (LF, mesmo formato nos 3 SOs).
func renderEnv(nome, chave, host, url string) string {
	return "SYNC_OUT_NODE_NOME=" + envVal(nome) + "\nSYNC_OUT_NODE_CHAVE=" + envVal(chave) +
		"\nSYNC_OUT_HS_HOST=" + envVal(host) + "\nSYNC_OUT_SOCKS_PORTA=1080\nSYNC_OUT_URL=" + envVal(url) + "\n"
}

// buildZip monta o zip do node em memória: .env + 4 scripts fixos (iguais para todo node).
func buildZip(nome, chave, host, url string) ([]byte, error) {
	arqs := []struct {
		nome string
		mode os.FileMode
		data string
	}{
		{".env", 0o600, renderEnv(nome, chave, host, url)},
		{"instalar.sh", 0o755, scripts.Publicos["linux.sh"]},
		{"instalar.command", 0o755, scripts.Publicos["macos.sh"]},
		{"instalar.bat", 0o644, scripts.Publicos["windows.bat"]},
		{"instalar.ps1", 0o644, scripts.Publicos["windows.ps1"]},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	now := time.Now()
	for _, f := range arqs {
		h := &zip.FileHeader{Name: f.nome, Method: zip.Deflate, Modified: now}
		h.SetMode(f.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------------------------------------------------------------- nome

// slugNode converte texto livre em [a-z0-9-] (até 40 caracteres); vazio vira "node".
func slugNode(s string) string {
	var b strings.Builder
	traco := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			traco = false
		} else if !traco && b.Len() > 0 {
			b.WriteByte('-')
			traco = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	if out == "" {
		return "node"
	}
	return out
}

func (s *ControlPlaneService) nomeUnico(ctx context.Context, base string) (string, error) {
	usados := map[string]bool{}
	ms, err := s.headscaleNodes(ctx)
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		usados[m.Nome] = true
	}
	for _, c := range s.chavesLocais() {
		if c.NomeNode != "" {
			usados[c.NomeNode] = true
		}
	}
	nome := base
	for i := 2; usados[nome]; i++ {
		sufixo := fmt.Sprintf("-%d", i)
		if len(base)+len(sufixo) > 41 {
			base = strings.Trim(base[:41-len(sufixo)], "-")
		}
		nome = base + sufixo
	}
	return nome, nil
}

// ---------------------------------------------------------------- serviço

// CriarInstaladorTailscale gera a chave de uso único e guarda o instalador em memória.
func (s *ControlPlaneService) CriarInstaladorTailscale(ctx context.Context, nome string, validadeHoras int) (InstaladorInfo, error) {
	if strings.TrimSpace(nome) == "" {
		nome = "node"
	}
	nome, err := s.nomeUnico(ctx, slugNode(nome))
	if err != nil {
		return InstaladorInfo{}, err
	}
	v, chave, err := s.criarChaveHS(ctx, CriarChaveReq{Descricao: "Instalador " + nome, ValidadeHoras: validadeHoras}, nome)
	if err != nil {
		return InstaladorInfo{}, err
	}
	exp, _ := time.Parse(time.RFC3339, v.ExpiraEm)
	s.tsMu.Lock()
	if s.tsInstaladores == nil {
		s.tsInstaladores = map[string]tsInstalador{}
	}
	s.tsInstaladores[v.ID] = tsInstalador{Nome: nome, Chave: chave, Expira: exp}
	s.tsMu.Unlock()
	s.tsHist("adicionar_node", nome, "instalador gerado, chave "+v.ID)
	return InstaladorInfo{ID: v.ID, Nome: nome, Estado: "aguardando_instalacao", ExpiraEm: v.ExpiraEm, CriadoEm: time.Now().Unix(), Baixavel: true}, nil
}

// ListarInstaladoresTailscale mostra o progresso dos nodes adicionados pelo painel.
func (s *ControlPlaneService) ListarInstaladoresTailscale(ctx context.Context) ([]InstaladorInfo, error) {
	ks, err := s.hsKeys(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := s.ListTailscaleMachines(ctx)
	if err != nil {
		return nil, err
	}
	chaves := map[string]hsPreAuthKey{}
	for _, k := range ks {
		chaves[string(k.ID)] = k
	}
	s.tsMu.Lock()
	mem := map[string]tsInstalador{}
	for k, v := range s.tsInstaladores {
		mem[k] = v
	}
	s.tsMu.Unlock()
	now := time.Now()
	out := []InstaladorInfo{}
	for id, c := range s.chavesLocais() {
		if c.NomeNode == "" {
			continue
		}
		k, ok := chaves[id]
		if !ok {
			continue
		}
		info := InstaladorInfo{ID: id, Nome: c.NomeNode, Estado: "aguardando_instalacao", ExpiraEm: k.Expiration, CriadoEm: c.CriadoEm}
		_, emMemoria := mem[id]
		info.Baixavel = emMemoria && k.status(now) == "ativa"
		for _, m := range ms {
			if m.ChaveID == id || (m.ChaveID == "" && m.Nome == c.NomeNode) {
				info.Nome, info.IP, info.Estado = m.Nome, m.IP, "conectado"
				if m.UsarComoSaida && m.IPPublico != "" {
					info.Estado, info.IPPublico = "saida_no_ar", m.IPPublico
				}
			}
		}
		if info.Estado == "aguardando_instalacao" && k.status(now) == "expirada" {
			info.Estado = "expirado"
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CriadoEm > out[j].CriadoEm })
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}

// BaixarInstaladorTailscale devolve o zip do node enquanto a chave não foi usada nem expirou.
// O zip é gerado na hora e nunca fica salvo.
func (s *ControlPlaneService) BaixarInstaladorTailscale(ctx context.Context, id string) (nomeArq, contentType string, data []byte, err error) {
	s.tsMu.Lock()
	ins, ok := s.tsInstaladores[id]
	s.tsMu.Unlock()
	if !ok || time.Now().After(ins.Expira) {
		return "", "", nil, notFound("link inválido ou expirado")
	}
	ks, err := s.hsKeys(ctx)
	if err != nil {
		return "", "", nil, err
	}
	ativa := false
	for _, k := range ks {
		if string(k.ID) == id && k.status(time.Now()) == "ativa" {
			ativa = true
		}
	}
	if !ativa {
		s.tsMu.Lock()
		delete(s.tsInstaladores, id)
		s.tsMu.Unlock()
		return "", "", nil, notFound("link inválido ou expirado")
	}
	b, err := buildZip(ins.Nome, ins.Chave, tsHSHost, tsURLPublica)
	if err != nil {
		return "", "", nil, internal("gerar zip", err)
	}
	return "sync-out-node-" + ins.Nome + ".zip", "application/zip", b, nil
}
