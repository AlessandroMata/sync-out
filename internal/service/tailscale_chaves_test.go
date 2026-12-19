package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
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
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, a.ID, "linux"); err == nil {
		t.Fatal("link de chave usada deveria ser inválido")
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, b.ID, "linux"); err != nil {
		t.Fatalf("link ativo deveria baixar: %v", err)
	}
	if err := cp.ExpirarChaveTailscale(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, b.ID, "linux"); err == nil {
		t.Fatal("link de chave expirada deveria ser inválido")
	}
	cp.tsMu.Lock()
	ins := cp.tsInstaladores[c.ID]
	ins.Expira = time.Now().Add(-time.Second)
	cp.tsInstaladores[c.ID] = ins
	cp.tsMu.Unlock()
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, c.ID, "deb"); err == nil {
		t.Fatal("link vencido deveria ser inválido")
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, "999", "linux"); err == nil {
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

func lerAr(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		t.Fatal("sem assinatura ar")
	}
	b = b[8:]
	out := map[string][]byte{}
	for len(b) > 0 {
		if len(b) < 60 || string(b[58:60]) != "`\n" {
			t.Fatalf("cabeçalho ar inválido")
		}
		var size int
		_, _ = fmt.Sscanf(strings.TrimSpace(string(b[48:58])), "%d", &size)
		name := strings.TrimSpace(string(b[:16]))
		out[name] = b[60 : 60+size]
		adv := 60 + size + size%2
		if adv > len(b) {
			adv = len(b)
		}
		b = b[adv:]
	}
	return out
}

func lerTarGz(t *testing.T, b []byte) (map[string]string, map[string]int64) {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	conteudo, modos := map[string]string{}, map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return conteudo, modos
		}
		if err != nil {
			t.Fatal(err)
		}
		d, _ := io.ReadAll(tr)
		conteudo[h.Name], modos[h.Name] = string(d), h.Mode
	}
}

func TestDeb_ArControlEData(t *testing.T) {
	deb, err := buildDeb("sala-2", "hskey-auth-abc'; rm -rf /", "hs.exemplo.com")
	if err != nil {
		t.Fatal(err)
	}
	ar := lerAr(t, deb)
	if string(ar["debian-binary"]) != "2.0\n" || len(ar) != 3 {
		t.Fatalf("membros ar = %v", len(ar))
	}
	ctl, cmodos := lerTarGz(t, ar["control.tar.gz"])
	for _, want := range []string{"Package: sync-out-node", "Depends: curl, ca-certificates", "Architecture: all", "Version:", "Maintainer:"} {
		if !strings.Contains(ctl["./control"], want) {
			t.Errorf("control sem %q:\n%s", want, ctl["./control"])
		}
	}
	if !strings.Contains(ctl["./postinst"], "systemd-run") || !strings.Contains(ctl["./postinst"], "/var/log/sync-out-node.log") ||
		!strings.Contains(ctl["./prerm"], "desinstalar") || cmodos["./postinst"] != 0o755 {
		t.Error("scripts de manutenção incompletos")
	}
	dat, dmodos := lerTarGz(t, ar["data.tar.gz"])
	if dmodos["./etc/sync-out-node/env"] != 0o600 || dmodos["./opt/sync-out-node/node-residencial.sh"] != 0o755 {
		t.Errorf("permissões = %v", dmodos)
	}
	env := dat["./etc/sync-out-node/env"]
	for _, want := range []string{"NOME='sala-2'", `CHAVE='hskey-auth-abc'\''; rm -rf /'`, "HS_HOST='hs.exemplo.com'"} {
		if !strings.Contains(env, want) {
			t.Errorf("env sem %q:\n%s", want, env)
		}
	}
	if !strings.Contains(dat["./opt/sync-out-node/node-residencial.sh"], "desinstalar") {
		t.Error("script ausente no data.tar")
	}
	if p, _ := exec.LookPath("bash"); p != "" {
		d := t.TempDir()
		_ = os.WriteFile(filepath.Join(d, "env"), []byte(env), 0o600)
		out, err := exec.Command("bash", "-c", `. "$1"; printf '%s' "$CHAVE"`, "x", filepath.Join(d, "env")).CombinedOutput()
		if err != nil || string(out) != "hskey-auth-abc'; rm -rf /" {
			t.Errorf("env lido pelo shell = %q (%v)", out, err)
		}
	}
}

// ---------------------------------------------------------------- instaladores por SO

func TestRender_EscapeSeguro(t *testing.T) {
	nome, chave := "x'; touch /tmp/pwn; echo '$(id)`id`", "k'ey\"$HOME"
	linux := renderLinux(nome, chave, "hs.exemplo.com")
	mac := renderMacos(nome, chave, "hs.exemplo.com")
	for so, s := range map[string]string{"linux": linux, "macos": mac} {
		if !strings.Contains(s, "NOME="+shq(nome)) || !strings.Contains(s, "CHAVE="+shq(chave)) || strings.Contains(s, "@@") {
			t.Errorf("%s: valores não embutidos/escapados", so)
		}
	}
	if !strings.Contains(linux, "desinstalar") || !strings.Contains(linux, "tailscale up") || strings.Count(linux, "#!") != 1 {
		t.Error("corpo do script linux incompleto")
	}
	win := renderWindows("a'b\u2019c", "k'1", "hs")
	if !strings.Contains(win, "$NOME = 'a''b\u2019\u2019c'") || !strings.Contains(win, "$CHAVE = 'k''1'") || strings.Contains(win, "@@") {
		t.Errorf("windows sem escape:\n%s", win[:600])
	}
	if strings.Contains(strings.ReplaceAll(win, "\r\n", ""), "\n") || !strings.HasPrefix(win, "@echo off\r\n") {
		t.Error(".bat deve ser todo CRLF")
	}
	if !strings.Contains(win, "#PS_INICIO") || strings.Count(win, "'#'+'PS_INICIO'") != 1 {
		t.Error("marcador do bloco PowerShell")
	}

	bash, _ := exec.LookPath("bash")
	if bash == "" {
		t.Skip("sem bash")
	}
	d := t.TempDir()
	for nome, s := range map[string]string{"l.sh": linux, "m.command": mac, "dep.sh": renderLinux("n", "c", "h")} {
		p := filepath.Join(d, nome)
		_ = os.WriteFile(p, []byte(s), 0o700)
		if out, err := exec.Command(bash, "-n", p).CombinedOutput(); err != nil {
			t.Errorf("bash -n %s: %v\n%s", nome, err, out)
		}
	}
	// o valor escapado volta idêntico quando o shell lê o cabeçalho
	hdr := strings.SplitN(linux, "PORTA_SOCKS=1080", 2)[0]
	out, err := exec.Command(bash, "-c", hdr+`printf '%s|%s' "$NOME" "$CHAVE"`).CombinedOutput()
	if err != nil || string(out) != nome+"|"+chave {
		t.Errorf("shell leu %q (%v)", out, err)
	}
	if _, err := os.Stat("/tmp/pwn"); err == nil {
		t.Error("injeção de comando executou")
	}
}

func TestBaixarInstalador_Formatos(t *testing.T) {
	cp, _ := newFakeTS(t)
	ctx := context.Background()
	i, err := cp.CriarInstaladorTailscale(ctx, "Minha Casa", 24)
	if err != nil {
		t.Fatal(err)
	}
	casos := map[string]struct{ arq, marca string }{
		"linux": {"sync-out-node-minha-casa.sh", "#!/usr/bin/env bash"}, "windows": {"sync-out-node-minha-casa.bat", "@echo off"},
		"macos": {"sync-out-node-minha-casa.command", "#!/bin/bash"}, "deb": {"sync-out-node-minha-casa.deb", "!<arch>"},
	}
	for so, want := range casos {
		nome, ct, data, err := cp.BaixarInstaladorTailscale(ctx, i.ID, so)
		if err != nil || nome != want.arq || ct == "" || !strings.HasPrefix(string(data), want.marca) {
			t.Errorf("%s: %q %q %v", so, nome, ct, err)
		}
		if so != "deb" && !strings.Contains(string(data), "SEGREDOSEGREDO") {
			t.Errorf("%s: sem a chave embutida", so)
		}
	}
	if _, _, _, err := cp.BaixarInstaladorTailscale(ctx, i.ID, "amiga"); err == nil {
		t.Error("so inválido deveria falhar")
	}
}
