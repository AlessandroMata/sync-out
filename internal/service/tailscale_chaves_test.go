package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/config"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/topology"
	"github.com/Resinat/Resin/scripts"
)

// fakeHS simula a API REST do Headscale 0.29 (ids uint64 como string).
type fakeHS struct {
	mu      sync.Mutex
	nextID  int
	keys    map[string]map[string]any
	nodes   []map[string]any
	users   []string
	calls   []string
	authIDs []string
}

func (f *fakeHS) node(id, nome, ip string, online bool, chave string) {
	n := map[string]any{"id": id, "givenName": nome, "ipAddresses": []string{ip}, "online": online, "tags": []string{"tag:residencial"}}
	if chave != "" {
		n["preAuthKey"] = map[string]any{"id": chave}
	}
	f.nodes = append(f.nodes, n)
}

func (f *fakeHS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer k" {
		http.Error(w, "nope", http.StatusUnauthorized)
		return
	}
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	p := r.URL.Path
	switch {
	case r.Method == "GET" && p == "/api/v1/user":
		us := []map[string]any{}
		for i, u := range f.users {
			us = append(us, map[string]any{"id": fmt.Sprint(i + 1), "name": u})
		}
		out(map[string]any{"users": us})
	case r.Method == "POST" && p == "/api/v1/user":
		f.users = append(f.users, body["name"].(string))
		out(map[string]any{"user": map[string]any{"id": fmt.Sprint(len(f.users)), "name": body["name"]}})
	case r.Method == "POST" && p == "/api/v1/preauthkey":
		f.nextID++
		id := fmt.Sprint(f.nextID)
		f.keys[id] = map[string]any{"id": id, "key": "hskey-auth-" + id + "AAAAAA-SEGREDOSEGREDOSEGREDOSEGREDO", "reusable": body["reusable"],
			"ephemeral": body["ephemeral"], "used": false, "expiration": body["expiration"], "createdAt": time.Now().UTC().Format(time.RFC3339),
			"aclTags": body["aclTags"]}
		out(map[string]any{"preAuthKey": f.keys[id]})
	case r.Method == "GET" && p == "/api/v1/preauthkey":
		ks := []any{}
		for _, k := range f.keys {
			ks = append(ks, k) // vaza a chave inteira de propósito: o painel nunca pode repassar
		}
		out(map[string]any{"preAuthKeys": ks})
	case r.Method == "POST" && p == "/api/v1/preauthkey/expire":
		f.keys[body["id"].(string)]["expiration"] = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
		out(map[string]any{})
	case r.Method == "GET" && p == "/api/v1/node":
		out(map[string]any{"nodes": f.nodes})
	case r.Method == "POST" && p == "/api/v1/auth/register":
		f.authIDs = append(f.authIDs, fmt.Sprint(body["authId"], "@", body["user"]))
		f.nextID++
		f.node(fmt.Sprint(100+f.nextID), "aprovada", "100.64.0.99", true, "")
		out(map[string]any{"node": f.nodes[len(f.nodes)-1]})
	case r.Method == "DELETE" && strings.HasPrefix(p, "/api/v1/node/"):
		id := strings.TrimPrefix(p, "/api/v1/node/")
		for i, n := range f.nodes {
			if n["id"] == id {
				f.nodes = append(f.nodes[:i], f.nodes[i+1:]...)
				break
			}
		}
		out(map[string]any{})
	default: // tags, rename, expire de nó
		out(map[string]any{})
	}
}

func newFakeTS(t *testing.T) (*ControlPlaneService, *fakeHS) {
	t.Helper()
	f := &fakeHS{keys: map[string]map[string]any{}}
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	subMgr := topology.NewSubscriptionManager()
	dir := t.TempDir()
	engine, closer, err := state.PersistenceBootstrap(filepath.Join(dir, "state"), filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer.Close() })
	return &ControlPlaneService{
		Pool: newNodeListTestPool(subMgr), SubMgr: subMgr, Engine: engine,
		EnvCfg: &config.EnvConfig{HeadscaleURL: hs.URL, HeadscaleAPIKey: "k"},
	}, f
}

func TestChaves_CriarListarExpirar(t *testing.T) {
	cp, f := newFakeTS(t)
	ctx := context.Background()
	resp, err := cp.CriarChaveTailscale(ctx, CriarChaveReq{Descricao: "casa da Ana", ValidadeHoras: 48})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Chave, "SEGREDOSEGREDO") || !strings.Contains(resp.Comando, "bash -s -- "+resp.Chave) ||
		!strings.Contains(resp.Comando, "node-residencial.sh") {
		t.Fatalf("resposta de criação sem chave/comando: %+v", resp)
	}
	if len(f.users) != 1 || f.users[0] != "residencial" {
		t.Fatalf("user residencial não foi criado: %v", f.users)
	}
	if got := f.keys[resp.ID]["aclTags"]; fmt.Sprint(got) != "[tag:residencial]" {
		t.Fatalf("tags padrão = %v", got)
	}

	cs, err := cp.ListarChavesTailscale(ctx)
	if err != nil || len(cs) != 1 {
		t.Fatalf("list = %v, %v", cs, err)
	}
	raw, _ := json.Marshal(cs)
	if strings.Contains(string(raw), "SEGREDO") || cs[0].Descricao != "casa da Ana" || cs[0].CriadoPor != "admin" || cs[0].Status != "ativa" {
		t.Fatalf("listagem vazou a chave ou perdeu dados locais: %s", raw)
	}

	if err := cp.ExpirarChaveTailscale(ctx, resp.ID); err != nil {
		t.Fatal(err)
	}
	cs, _ = cp.ListarChavesTailscale(ctx)
	if cs[0].Status != "expirada" {
		t.Fatalf("status = %q", cs[0].Status)
	}
	if _, err := cp.CriarChaveTailscale(ctx, CriarChaveReq{ValidadeHoras: 721}); err == nil {
		t.Fatal("validade fora de 1..720 deveria falhar")
	}
	h, _ := cp.HistoricoTailscale(10)
	if len(h) != 2 || h[0].Acao != "expirar_chave" || h[1].Acao != "criar_chave" || h[0].Quem != "admin" {
		t.Fatalf("histórico = %+v", h)
	}
}

func TestAprovar_PorURLEPorCodigo(t *testing.T) {
	cp, f := newFakeTS(t)
	ctx := context.Background()
	for _, in := range []string{"https://hs.originworks.com.br/register/AbCdEfGh12345678", "AbCdEfGh12345678", "visite: http://127.0.0.1:18080/register/AbCdEfGh12345678?x=1"} {
		m, err := cp.AprovarMaquinaTailscale(ctx, in, "máquina da sala")
		if err != nil || m.Nome != "aprovada" {
			t.Fatalf("aprovar(%q) = %+v, %v", in, m, err)
		}
	}
	for _, a := range f.authIDs {
		if a != "AbCdEfGh12345678@residencial" {
			t.Fatalf("authId/user = %q", a)
		}
	}
	if _, err := cp.AprovarMaquinaTailscale(ctx, "x y/../??", ""); err == nil {
		t.Fatal("código inválido deveria falhar")
	}
	if !strings.Contains(strings.Join(f.calls, ","), "POST /api/v1/node/102/tags") {
		t.Fatalf("tag residencial não foi aplicada: %v", f.calls)
	}
}

func TestRemover_DesligaSaidaEExigeMotivo(t *testing.T) {
	cp, f := newFakeTS(t)
	ctx := context.Background()
	f.node("7", "node-a", "100.64.0.7", true, "")
	if err := cp.SetTailscaleMachineEgress(ctx, "node-a", true); err != nil {
		t.Fatal(err)
	}
	if !cp.temSaida("node-a") {
		t.Fatal("saída deveria existir")
	}
	if err := cp.RemoverMaquinaTailscale(ctx, "7", "  "); err == nil {
		t.Fatal("motivo é obrigatório")
	}
	if err := cp.RemoverMaquinaTailscale(ctx, "7", "máquina vendida"); err != nil {
		t.Fatal(err)
	}
	if cp.temSaida("node-a") || len(f.nodes) != 0 {
		t.Fatal("saída/nó deveriam ter sido removidos")
	}
	h, _ := cp.HistoricoTailscale(10)
	if len(h) != 2 || h[0].Acao != "remover" || h[0].Motivo != "máquina vendida" || h[0].Maquina != "node-a" || h[1].Acao != "saida_off" {
		t.Fatalf("histórico = %+v", h)
	}

	f.node("8", "node-b", "100.64.0.8", true, "")
	_ = cp.SetTailscaleMachineEgress(ctx, "node-b", true)
	if err := cp.ExpirarMaquinaTailscale(ctx, "8", "teste"); err != nil || cp.temSaida("node-b") {
		t.Fatalf("expirar deve desligar a saída: %v", err)
	}
}

func TestInstalador_NomeUnicoLinkEAutoSaida(t *testing.T) {
	cp, f := newFakeTS(t)
	ctx := context.Background()
	f.node("5", "sala", "100.64.0.5", true, "")

	a, err := cp.CriarInstaladorTailscale(ctx, "Sala", 24)
	if err != nil || a.Nome != "sala-2" {
		t.Fatalf("nome único = %+v, %v", a, err)
	}
	b, _ := cp.CriarInstaladorTailscale(ctx, "  ", 24)
	c, _ := cp.CriarInstaladorTailscale(ctx, "", 24)
	if b.Nome != "node" || c.Nome != "node-2" {
		t.Fatalf("default node: %q %q", b.Nome, c.Nome)
	}

	// progresso: aguardando -> conectado
	is, _ := cp.ListarInstaladoresTailscale(ctx)
	if len(is) != 3 || is[0].Estado != "aguardando_instalacao" || !is[0].Baixavel {
		t.Fatalf("progresso inicial = %+v", is)
	}
	f.node("9", "sala-2", "100.64.0.9", true, a.ID)
	f.keys[a.ID]["used"] = true
	if err := cp.SyncTailscaleMachines(ctx); err != nil {
		t.Fatal(err)
	}
	if !cp.temSaida("sala-2") {
		t.Fatal("máquina da chave deveria virar saída automaticamente")
	}
	var got InstaladorInfo
	is, _ = cp.ListarInstaladoresTailscale(ctx)
	for _, i := range is {
		if i.ID == a.ID {
			got = i
		}
	}
	if got.Estado != "conectado" || got.IP != "100.64.0.9" || got.Baixavel {
		t.Fatalf("depois de conectar = %+v", got)
	}

	// link inválido: chave usada, chave expirada, link vencido
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, a.ID); err == nil {
		t.Fatal("link de chave usada deveria ser inválido")
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, b.ID); err != nil {
		t.Fatalf("link ativo deveria baixar: %v", err)
	}
	if err := cp.ExpirarChaveTailscale(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, b.ID); err == nil {
		t.Fatal("link de chave expirada deveria ser inválido")
	}
	cp.tsMu.Lock()
	ins := cp.tsInstaladores[c.ID]
	ins.Expira = time.Now().Add(-time.Second)
	cp.tsInstaladores[c.ID] = ins
	cp.tsMu.Unlock()
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, c.ID); err == nil {
		t.Fatal("link vencido deveria ser inválido")
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, "999"); err == nil {
		t.Fatal("id desconhecido deveria ser inválido")
	}
}

func TestSlugNode(t *testing.T) {
	for in, want := range map[string]string{"": "node", "Casa d'Ana!": "casa-d-ana", "  --X--  ": "x", "ÁÉ": "node", "a_b c": "a-b-c"} {
		if got := slugNode(in); got != want {
			t.Errorf("slugNode(%q) = %q, quero %q", in, got, want)
		}
	}
	if got := slugNode(strings.Repeat("a", 80)); len(got) != 40 {
		t.Errorf("tamanho = %d", len(got))
	}
}

// ---------------------------------------------------------------- .deb

// ---------------------------------------------------------------- zip por node

func lerZip(t *testing.T, b []byte) (map[string]string, map[string]os.FileMode) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	conteudo, modos := map[string]string{}, map[string]os.FileMode{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		d, _ := io.ReadAll(rc)
		_ = rc.Close()
		conteudo[f.Name], modos[f.Name] = string(d), f.Mode()
	}
	return conteudo, modos
}

func TestBaixarInstalador_ZipFixoEEnvPorNode(t *testing.T) {
	cp, _ := newFakeTS(t)
	ctx := context.Background()
	var zips []map[string]string
	for _, n := range []string{"Minha Casa", "Sala 2"} {
		i, err := cp.CriarInstaladorTailscale(ctx, n, 24)
		if err != nil {
			t.Fatal(err)
		}
		nome, ct, data, err := cp.BaixarInstaladorTailscale(ctx, i.ID)
		if err != nil || ct != "application/zip" || nome != "sync-out-node-"+i.Nome+".zip" {
			t.Fatalf("%q %q %v", nome, ct, err)
		}
		c, modos := lerZip(t, data)
		if len(c) != 5 {
			t.Fatalf("zip deve ter exatamente 5 arquivos, tem %d", len(c))
		}
		for _, a := range []string{".env", "instalar.sh", "instalar.command", "instalar.bat", "instalar.ps1"} {
			if _, ok := c[a]; !ok {
				t.Fatalf("zip sem %s", a)
			}
		}
		env := c[".env"]
		for _, want := range []string{"SYNC_OUT_NODE_NOME=" + i.Nome + "\n", "SYNC_OUT_NODE_CHAVE=hskey-auth-", "SEGREDOSEGREDO",
			"SYNC_OUT_HS_HOST=hs.originworks.com.br\n", "SYNC_OUT_SOCKS_PORTA=1080\n", "SYNC_OUT_URL=https://sync-out.originworks.com.br\n"} {
			if !strings.Contains(env, want) {
				t.Errorf(".env sem %q:\n%s", want, env)
			}
		}
		if strings.Contains(env, "\r") {
			t.Error(".env deve ser LF")
		}
		// modos: executável em .sh/.command
		if modos["instalar.sh"]&0o111 == 0 || modos["instalar.command"]&0o111 == 0 || modos["instalar.bat"]&0o111 != 0 {
			t.Errorf("modos = %v", modos)
		}
		// finais de linha: LF em sh/command, CRLF em bat/ps1
		for _, a := range []string{"instalar.sh", "instalar.command"} {
			if strings.Contains(c[a], "\r") {
				t.Errorf("%s deve ser LF", a)
			}
		}
		for _, a := range []string{"instalar.bat", "instalar.ps1"} {
			if strings.Contains(strings.ReplaceAll(c[a], "\r\n", ""), "\n") || !strings.Contains(c[a], "\r\n") {
				t.Errorf("%s deve ser todo CRLF", a)
			}
		}
		// scripts sem segredo
		for a, d := range c {
			if a != ".env" && (strings.Contains(d, "SEGREDOSEGREDO") || strings.Contains(d, "hskey")) {
				t.Errorf("%s tem chave embutida", a)
			}
		}
		zips = append(zips, c)
	}
	if zips[0][".env"] == zips[1][".env"] {
		t.Error(".env deve diferir entre nodes")
	}
	for _, a := range []string{"instalar.sh", "instalar.command", "instalar.bat", "instalar.ps1"} {
		if sha256.Sum256([]byte(zips[0][a])) != sha256.Sum256([]byte(zips[1][a])) {
			t.Errorf("%s deve ser idêntico entre nodes", a)
		}
	}
	// os scripts do zip são os mesmos servidos em /instalar/*
	for a, pub := range map[string]string{"instalar.sh": "linux.sh", "instalar.command": "macos.sh", "instalar.bat": "windows.bat", "instalar.ps1": "windows.ps1"} {
		if zips[0][a] != scripts.Publicos[pub] {
			t.Errorf("%s difere de /instalar/%s", a, pub)
		}
	}
}

func TestRenderEnv_EscapaQuebraDeLinha(t *testing.T) {
	env := renderEnv("a\nSYNC_OUT_URL=http://evil", "k\r\nX=1", "hs", "https://u")
	if strings.Count(env, "\n") != 5 || strings.Contains(env, "\r") || strings.Contains(env, "\nSYNC_OUT_URL=http://evil") {
		t.Errorf("env injetável:\n%q", env)
	}
}

func TestScriptsInstalador_Sintaxe(t *testing.T) {
	d := t.TempDir()
	if bash, _ := exec.LookPath("bash"); bash != "" {
		for nome, pub := range map[string]string{"instalar.sh": "linux.sh", "instalar.command": "macos.sh"} {
			p := filepath.Join(d, nome)
			_ = os.WriteFile(p, []byte(scripts.Publicos[pub]), 0o700)
			if out, err := exec.Command(bash, "-n", p).CombinedOutput(); err != nil {
				t.Errorf("bash -n %s: %v\n%s", nome, err, out)
			}
		}
	}
	if pwsh, _ := exec.LookPath("pwsh"); pwsh != "" {
		p := filepath.Join(d, "instalar.ps1")
		_ = os.WriteFile(p, []byte(scripts.Publicos["windows.ps1"]), 0o600)
		cmd := `$e=$null; [void][Management.Automation.Language.Parser]::ParseFile($args[0],[ref]$null,[ref]$e); if ($e.Count) { $e | Out-String; exit 1 }`
		if out, err := exec.Command(pwsh, "-NoProfile", "-Command", cmd, p).CombinedOutput(); err != nil {
			t.Errorf("parser powershell: %v\n%s", err, out)
		}
	}
}
