# Saídas residenciais via Headscale

Cada node roda `tailscale` (tag `tag:residencial`) + sing-box SOCKS5 escutando
só no IP tailscale, porta 1080. O sync-out entra na tailnet com `tag:sync-out`
e trata cada node como uma saída SOCKS5 (tipo `residencial`). A ACL do
Headscale só permite `tag:sync-out -> tag:residencial:1080`.

## Configuração do sync-out

| Env | Descrição |
|---|---|
| `RESIN_HEADSCALE_URL` | URL da API do Headscale (ex.: `http://headscale:8080`) |
| `RESIN_HEADSCALE_API_KEY` | chave de API: `docker exec headscale headscale apikeys create --expiration 365d` |

Sem `RESIN_HEADSCALE_URL` o recurso fica desligado. O tráfego até `100.64.x.x`
exige a tailnet: veja `deploy/compose.residencial.yml` (sidecar tailscale +
`network_mode: service:tailscale`).

## API (admin, sob `/api/v1/tailscale`)

Máquinas:
- `GET /maquinas` — nodes do Headscale (`id`, `nome`, `ip`, `online`, `last_seen`, `tags`,
  `usar_como_saida`, `ip_publico` medido quando é saída).
- `PUT /maquinas/{nome}` `{"usar_como_saida": true|false}` — cria/remove a saída
  `socks5://<ip>:1080` (subscription local `tailscale:<nome>`, tag = nome, tipo `residencial`).
- `POST /maquinas/{id}/renomear` `{nome}`; `POST /maquinas/{id}/expirar`;
  `DELETE /maquinas/{id}?motivo=` (motivo obrigatório); `POST /maquinas/{id}/tags` `{tags}`.
  Expirar/remover uma máquina que é saída desliga a saída antes.

Chaves de convite (user `residencial`, criado no boot se faltar):
- `GET /chaves` — id, prefixo (nunca a chave inteira), reutilizavel, efemera, usada, status
  (`ativa|usada|expirada`), expira_em, criada_em, tags, descricao, criado_por.
- `POST /chaves` `{descricao, reutilizavel=false, efemera=false, validade_horas=24 (1..720),
  tags=["tag:residencial"]}` — devolve a **chave inteira uma única vez** + o comando
  `curl -fsSL <script> | sudo bash -s -- <CHAVE>`.
- `POST /chaves/{id}/expirar` — revoga.

Aprovação manual: `POST /aprovar` `{chave_maquina, descricao}` aceita a URL
`.../register/<código>` inteira ou só o código; registra a máquina no user `residencial`
(`POST /api/v1/auth/register` do Headscale 0.29) e aplica `tag:residencial`. A 0.29 **não lista
máquinas pendentes** (ficam só em memória no Headscale), então a aprovação é sempre por código colado.

Instalador "Adicionar node" (arquivo único com chave e nome embutidos, sem arquivo de config):
- `POST /instaladores` `{nome="node", validade_horas=24}` — nome vira slug `[a-z0-9-]`, único
  (`-2`, `-3`...); gera chave de uso único (tag residencial) e devolve `{id, nome, ...}`.
- `GET /instaladores` — progresso: `aguardando_instalacao` → `conectado` → `saida_no_ar` (com IP).
- `GET /instaladores/{id}?so=linux|windows|macos` (ou `/instaladores/{id}.deb`) — baixa
  `sync-out-node-<nome>.sh | .bat | .command | .deb`. Vale só enquanto a chave não foi usada nem
  expirou; o arquivo é gerado na hora e a chave inteira fica só em memória (reiniciar o sync-out
  invalida os links pendentes). Desinstalar: rodar o mesmo arquivo com o argumento `desinstalar`
  (no `.bat`, rodar de novo e escolher D).
- A máquina que entra com a chave do instalador vira saída residencial sozinha ao ficar online.

`GET /historico` — quem, quando, ação, máquina, motivo (tabela local `tailscale_historico`;
descrições das chaves ficam em `tailscale_chaves`, migração 26).

A cada 30 s o sync-out reconcilia com o Headscale: máquina offline => a
subscription da máquina é desativada (sai dos candidatos na hora); volta quando
fica online.

## Adicionar um node

Pelo painel (Máquinas Tailscale → **Adicionar node**): escolha nome e sistema, baixe o arquivo e
rode na máquina:

| Sistema | Arquivo | Como rodar |
|---|---|---|
| Linux | `sync-out-node-<nome>.sh` | `sudo bash sync-out-node-<nome>.sh` |
| Linux (.deb) | `sync-out-node-<nome>.deb` | dois cliques ou `sudo apt install ./arquivo.deb` |
| Windows | `sync-out-node-<nome>.bat` | duplo clique, responder "Sim" |
| macOS | `sync-out-node-<nome>.command` | duplo clique (pede a senha; precisa do Homebrew para o Tailscale) |

Todos instalam tailscale, cloudflared e sing-box pelos canais oficiais, criam o serviço `hs-tunel`
(`cloudflared access tcp`), entram com `tailscale up --hostname=<nome>`, sobem o SOCKS5 em
`<ip tailscale>:1080` e iniciam sozinhos no boot. Idempotentes; log em `/var/log/sync-out-node.log`
(Windows: `C:\ProgramData\sync-out-node\instalador.log`). O computador precisa ficar ligado e sem dormir.

Por linha de comando (uso avançado): gere uma chave na aba "Chaves de convite" e rode
`curl -fsSL https://raw.githubusercontent.com/AlessandroMata/sync-out/master/scripts/node-residencial.sh | sudo bash -s -- <CHAVE>`
(nome opcional: `NOME=meu-node` antes do `bash`).

## Acesso ao Headscale pelo túnel Cloudflare (CGNAT)

O w242 está atrás de CGNAT, sem porta de entrada. O Headscale é publicado no túnel Cloudflare
`sync-out-242` como **TCP** (`hs.originworks.com.br` → `tcp://headscale:8080`). O modo HTTP do
túnel não serve: a Cloudflare não repassa o upgrade do protocolo de controle do Tailscale (testado
em 18/12/2026, erro 500 em `/machine/register`).

Cada node roda `cloudflared access tcp --hostname hs.originworks.com.br --url 127.0.0.1:18080`
(serviço `hs-tunel`, criado pelo script) e o Tailscale usa `--login-server=http://127.0.0.1:18080`.
O protocolo de controle do Tailscale (Noise) já é cifrado, então HTTP local é seguro.
`server_url` do Headscale = `http://127.0.0.1:18080`. O sidecar do sync-out, na mesma rede Docker,
usa `http://headscale:8080` direto. Provado em 18/12/2026: cliente de teste registrou e ficou Running.
