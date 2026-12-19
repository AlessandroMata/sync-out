package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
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

// ---------------------------------------------------------------- escape e render

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var psEsc = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

func psq(s string) string { return "'" + psEsc.Replace(s) + "'" }

func fill(tmpl string, q func(string) string, nome, chave, host string) string {
	return strings.NewReplacer("@@NOME@@", q(nome), "@@CHAVE@@", q(chave), "@@HS_HOST@@", q(host)).Replace(tmpl)
}

func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

func renderLinux(nome, chave, host string) string {
	corpo := scripts.NodeResidencialSh
	if i := strings.Index(corpo, "\n"); i >= 0 && strings.HasPrefix(corpo, "#!") {
		corpo = corpo[i+1:]
	}
	return strings.Replace(fill(scripts.LinuxTmpl, shq, nome, chave, host), "@@CORPO@@", corpo, 1)
}

func renderWindows(nome, chave, host string) string {
	return crlf(fill(scripts.WindowsTmpl, psq, nome, chave, host))
}

func renderMacos(nome, chave, host string) string {
	return fill(scripts.MacosTmpl, shq, nome, chave, host)
}

// ---------------------------------------------------------------- .deb em Go puro

func tarGz(files []debFile) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	now := time.Now()
	for _, f := range files {
		h := &tar.Header{Name: f.Name, Mode: f.Mode, ModTime: now, Uname: "root", Gname: "root", Format: tar.FormatGNU}
		if strings.HasSuffix(f.Name, "/") {
			h.Typeflag = tar.TypeDir
		} else {
			h.Typeflag, h.Size = tar.TypeReg, int64(len(f.Data))
		}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := tw.Write([]byte(f.Data)); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type debFile struct {
	Name string
	Mode int64
	Data string
}

func arMember(buf *bytes.Buffer, name string, data []byte) {
	fmt.Fprintf(buf, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, time.Now().Unix(), 0, 0, "100644", len(data))
	buf.Write(data)
	if len(data)%2 == 1 {
		buf.WriteByte('\n')
	}
}

const debPostinst = `#!/bin/sh
set -e
case "$1" in
configure)
  chmod 600 /etc/sync-out-node/env
  # em segundo plano: o apt/dpkg ainda segura o lock e o instalador gráfico não pode travar
  systemd-run --unit=sync-out-node-instalar --description="Instalacao do node sync-out" \
    /bin/sh -c '/opt/sync-out-node/node-residencial.sh >> /var/log/sync-out-node.log 2>&1' \
    || (nohup /opt/sync-out-node/node-residencial.sh >> /var/log/sync-out-node.log 2>&1 &)
  ;;
esac
exit 0
`

const debPrerm = `#!/bin/sh
set -e
case "$1" in
remove|purge)
  /opt/sync-out-node/node-residencial.sh desinstalar >> /var/log/sync-out-node.log 2>&1 || true
  ;;
esac
exit 0
`

const debPostrm = `#!/bin/sh
set -e
if [ "$1" = purge ]; then
  rm -rf /etc/sync-out-node /opt/sync-out-node
fi
exit 0
`

func buildDeb(nome, chave, host string) ([]byte, error) {
	control := "Package: sync-out-node\nVersion: 1.0\nArchitecture: all\nMaintainer: sync-out <noreply@sync-out.local>\n" +
		"Depends: curl, ca-certificates\nSection: net\nPriority: optional\n" +
		"Description: Node residencial do sync-out (" + nome + ")\n Instala tailscale, cloudflared e sing-box e liga esta maquina como saida residencial.\n"
	ctl, err := tarGz([]debFile{
		{"./", 0o755, ""}, {"./control", 0o644, control},
		{"./postinst", 0o755, debPostinst}, {"./prerm", 0o755, debPrerm}, {"./postrm", 0o755, debPostrm},
	})
	if err != nil {
		return nil, err
	}
	env := "NOME=" + shq(nome) + "\nCHAVE=" + shq(chave) + "\nHS_HOST=" + shq(host) + "\nPORTA_SOCKS=1080\n"
	dat, err := tarGz([]debFile{
		{"./", 0o755, ""}, {"./opt/", 0o755, ""}, {"./opt/sync-out-node/", 0o755, ""},
		{"./opt/sync-out-node/node-residencial.sh", 0o755, scripts.NodeResidencialSh},
		{"./etc/", 0o755, ""}, {"./etc/sync-out-node/", 0o755, ""}, {"./etc/sync-out-node/env", 0o600, env},
	})
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString("!<arch>\n")
	arMember(&out, "debian-binary", []byte("2.0\n"))
	arMember(&out, "control.tar.gz", ctl)
	arMember(&out, "data.tar.gz", dat)
	return out.Bytes(), nil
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

// BaixarInstaladorTailscale devolve o arquivo (linux|windows|macos|deb) enquanto a chave
// não foi usada nem expirou. O arquivo é gerado na hora e nunca fica salvo.
func (s *ControlPlaneService) BaixarInstaladorTailscale(ctx context.Context, id, formato string) (nomeArq, contentType string, data []byte, err error) {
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
	base := "sync-out-node-" + ins.Nome
	switch formato {
	case "", "linux":
		return base + ".sh", "text/x-shellscript; charset=utf-8", []byte(renderLinux(ins.Nome, ins.Chave, tsHSHost)), nil
	case "windows":
		return base + ".bat", "application/x-bat; charset=utf-8", []byte(renderWindows(ins.Nome, ins.Chave, tsHSHost)), nil
	case "macos":
		return base + ".command", "text/x-shellscript; charset=utf-8", []byte(renderMacos(ins.Nome, ins.Chave, tsHSHost)), nil
	case "deb":
		b, err := buildDeb(ins.Nome, ins.Chave, tsHSHost)
		if err != nil {
			return "", "", nil, internal("gerar .deb", err)
		}
		return base + ".deb", "application/vnd.debian.binary-package", b, nil
	}
	return "", "", nil, invalidArg("so deve ser linux, windows, macos ou deb")
}
