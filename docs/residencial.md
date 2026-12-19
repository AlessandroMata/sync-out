# Saídas residenciais via Headscale

Cada casa roda `tailscale` (tag `tag:residencial`) + sing-box SOCKS5 escutando
só no IP tailscale, porta 1080. O sync-out entra na tailnet com `tag:sync-out`
e trata cada casa como uma saída SOCKS5 (tipo `residencial`). A ACL do
Headscale só permite `tag:sync-out -> tag:residencial:1080`.

## Configuração do sync-out

| Env | Descrição |
|---|---|
| `RESIN_HEADSCALE_URL` | URL da API do Headscale (ex.: `http://headscale:8080`) |
| `RESIN_HEADSCALE_API_KEY` | chave de API: `docker exec headscale headscale apikeys create --expiration 365d` |

Sem `RESIN_HEADSCALE_URL` o recurso fica desligado. O tráfego até `100.64.x.x`
exige a tailnet: veja `deploy/compose.residencial.yml` (sidecar tailscale +
`network_mode: service:tailscale`).

## API

- `GET /api/v1/tailscale/maquinas` — nodes do Headscale (`nome`, `ip`, `online`,
  `last_seen`, `tags`, `usar_como_saida`, `ip_publico` medido quando é saída).
- `PUT /api/v1/tailscale/maquinas/{nome}` `{"usar_como_saida": true|false}` —
  cria/remove a saída `socks5://<ip>:1080` (subscription local `tailscale:<nome>`,
  tag = nome, tipo `residencial`).

A cada 30 s o sync-out reconcilia com o Headscale: máquina offline => a
subscription da máquina é desativada (sai dos candidatos na hora); volta quando
fica online. O estado persiste nas próprias subscriptions (não há tabela nova).

## Adicionar uma casa

1. No host do Headscale, gerar a authkey (0.29; tags dispensam `--user` em
   versões recentes, senão passe `--user <id>` — `headscale users list`):

   ```
   docker exec headscale headscale preauthkeys create --reusable --expiration 24h --tags tag:residencial
   # se exigir usuário: ... preauthkeys create --user <id> --reusable --expiration 24h --tags tag:residencial
   ```

2. Na máquina da casa (Debian/Ubuntu), como root:

   ```
   sudo ./scripts/casa-residencial.sh <AUTHKEY>
   ```

   Idempotente: instala tailscale e sing-box, faz `tailscale up`, gera
   `/etc/sing-box/config.json` (SOCKS5 em `<ip tailscale>:1080`, sem auth,
   outbound direct) e o serviço `sing-box-residencial` (espera o IP tailscale,
   `Restart=always`).

3. No painel, "Máquinas Tailscale": marque "usar como saída residencial".

## Acesso ao Headscale pelo túnel Cloudflare (CGNAT)

O w242 está atrás de CGNAT, sem porta de entrada. O Headscale é publicado no túnel Cloudflare
`sync-out-242` como **TCP** (`hs.originworks.com.br` → `tcp://headscale:8080`). O modo HTTP do
túnel não serve: a Cloudflare não repassa o upgrade do protocolo de controle do Tailscale (testado
em 18/12/2026, erro 500 em `/machine/register`).

Cada casa roda `cloudflared access tcp --hostname hs.originworks.com.br --url 127.0.0.1:18080`
(serviço `hs-tunel`, criado pelo script) e o Tailscale usa `--login-server=http://127.0.0.1:18080`.
O protocolo de controle do Tailscale (Noise) já é cifrado, então HTTP local é seguro.
`server_url` do Headscale = `http://127.0.0.1:18080`. O sidecar do sync-out, na mesma rede Docker,
usa `http://headscale:8080` direto. Provado em 18/12/2026: cliente de teste registrou e ficou Running.
