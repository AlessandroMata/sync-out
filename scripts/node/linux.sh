#!/usr/bin/env bash
# SYNC_OUT_INSTALADOR linux
# Instalador do node residencial sync-out (Debian/Ubuntu). Sem segredo: tudo vem do .env do node.
# Instalar:     sudo bash instalar.sh [caminho/do/.env]     (sem argumento: usa o .env desta pasta)
# Desinstalar:  sudo bash instalar.sh desinstalar
# Idempotente. Log em /var/log/sync-out-node.log.
set -euo pipefail

ACAO=instalar; ARQ=""
for a in "$@"; do if [ "$a" = desinstalar ]; then ACAO=desinstalar; else ARQ="$a"; fi; done
[ "$(id -u)" -eq 0 ] || { echo "rode como root: sudo bash $0" >&2; exit 1; }
mkdir -p /var/log
exec > >(tee -a /var/log/sync-out-node.log) 2>&1
echo "== sync-out-node $ACAO $(date)"

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
H="$(getent passwd "${SUDO_USER:-root}" | cut -d: -f6)"
GUARDADO=/etc/sync-out-node/node.env
CONF=/etc/sing-box/config.json
LOGIN_SERVER="http://127.0.0.1:18080"   # cloudflared access tcp local -> túnel -> Headscale

if [ "$ACAO" = desinstalar ]; then
  tailscale logout 2>/dev/null || true
  for u in hs-tunel sing-box-residencial; do
    systemctl disable --now "$u" 2>/dev/null || true
    rm -f "/etc/systemd/system/$u.service"
  done
  rm -f "$CONF"; rm -rf /etc/sync-out-node
  systemctl daemon-reload
  echo "ok: node removido (tailscale, cloudflared e sing-box continuam instalados)"
  exit 0
fi

# ---- acha e lê o .env
ENVF=""
if [ -n "$ARQ" ]; then
  [ -f "$ARQ" ] || { echo "arquivo não encontrado: $ARQ" >&2; exit 1; }
  ENVF="$(readlink -f "$ARQ")"
else
  c=()
  for f in "$DIR/.env" "$DIR"/sync-out-node-*.env "$H"/Downloads/sync-out-node-*.env; do [ -f "$f" ] && c+=("$(readlink -f "$f")"); done
  mapfile -t c < <(printf '%s\n' "${c[@]:-}" | sort -u | sed '/^$/d')
  if [ "${#c[@]}" -eq 1 ]; then ENVF="${c[0]}"
  elif [ "${#c[@]}" -gt 1 ]; then
    echo "Vários arquivos .env encontrados:"; i=1; for f in "${c[@]}"; do echo "  $i) $f"; i=$((i+1)); done
    [ -r /dev/tty ] || { echo "passe o caminho: sudo bash $0 <arquivo.env>" >&2; exit 1; }
    printf "Escolha o número: "; read -r n </dev/tty
    ENVF="${c[$((n-1))]:-}"; [ -n "$ENVF" ] || { echo "escolha inválida" >&2; exit 1; }
  elif [ -f "$GUARDADO" ]; then ENVF="$GUARDADO"
  fi
fi
[ -n "$ENVF" ] || { echo "não achei o .env do node (baixe o zip no painel e rode na mesma pasta)" >&2; exit 1; }
echo "usando $ENVF"
SYNC_OUT_NODE_NOME=""; SYNC_OUT_NODE_CHAVE=""; SYNC_OUT_HS_HOST=""; SYNC_OUT_SOCKS_PORTA=1080; SYNC_OUT_URL=""
while IFS= read -r l || [ -n "$l" ]; do
  l="${l%$'\r'}"
  case "$l" in
    SYNC_OUT_NODE_NOME=*|SYNC_OUT_NODE_CHAVE=*|SYNC_OUT_HS_HOST=*|SYNC_OUT_SOCKS_PORTA=*|SYNC_OUT_URL=*)
      v="${l#*=}"; v="${v#\"}"; v="${v%\"}"; printf -v "${l%%=*}" '%s' "$v" ;;
  esac
done < "$ENVF"
NOME="$SYNC_OUT_NODE_NOME"; CHAVE="$SYNC_OUT_NODE_CHAVE"; HS_HOST="${SYNC_OUT_HS_HOST:-hs.originworks.com.br}"; PORT="$SYNC_OUT_SOCKS_PORTA"
[[ "$NOME" =~ ^[a-z0-9]([a-z0-9-]{0,40}[a-z0-9])?$ ]] || { echo "SYNC_OUT_NODE_NOME inválido no .env" >&2; exit 1; }
[[ "$CHAVE" =~ ^[A-Za-z0-9_:.-]*$ ]] || { echo "SYNC_OUT_NODE_CHAVE inválida no .env" >&2; exit 1; }
[[ "$HS_HOST" =~ ^[A-Za-z0-9.-]+$ ]] || { echo "SYNC_OUT_HS_HOST inválido no .env" >&2; exit 1; }
[[ "$PORT" =~ ^[0-9]{1,5}$ ]] || { echo "SYNC_OUT_SOCKS_PORTA inválida no .env" >&2; exit 1; }

# ---- usa a versão mais nova do instalador, se o servidor responder (senão segue com esta)
if [ -z "${SYNC_OUT_ATUALIZADO:-}" ] && [ -n "$SYNC_OUT_URL" ]; then
  T="$(mktemp)"
  if curl -fsSL -m 15 "$SYNC_OUT_URL/instalar/linux.sh" -o "$T" 2>/dev/null && bash -n "$T" 2>/dev/null && grep -q '^# SYNC_OUT_INSTALADOR' "$T"; then
    echo "usando instalador atualizado de $SYNC_OUT_URL"
    SYNC_OUT_ATUALIZADO=1 exec bash "$T" "$ENVF"
  fi
  rm -f "$T"
fi

# espera o lock do apt
apt-get() { command apt-get -o DPkg::Lock::Timeout=600 "$@"; }
apt-get update -qq
apt-get install -y -qq curl ca-certificates gnupg

command -v tailscale >/dev/null || curl -fsSL https://tailscale.com/install.sh | sh

if ! command -v sing-box >/dev/null; then
  mkdir -p /etc/apt/keyrings
  curl -fsSL https://sing-box.app/gpg.key -o /etc/apt/keyrings/sagernet.asc
  chmod a+r /etc/apt/keyrings/sagernet.asc
  echo 'deb [arch=any signed-by=/etc/apt/keyrings/sagernet.asc] https://deb.sagernet.org/ * *' > /etc/apt/sources.list.d/sagernet.list
  apt-get update -qq
  apt-get install -y -qq sing-box
fi

if ! command -v cloudflared >/dev/null; then
  mkdir -p --mode=0755 /usr/share/keyrings
  curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg -o /usr/share/keyrings/cloudflare-main.gpg
  echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' > /etc/apt/sources.list.d/cloudflared.list
  apt-get update -qq
  apt-get install -y -qq cloudflared
fi
cat > /etc/systemd/system/hs-tunel.service <<UNIT
[Unit]
Description=Headscale do sync-out via tunel Cloudflare (127.0.0.1:18080)
After=network-online.target
Wants=network-online.target
Before=tailscaled.service

[Service]
ExecStart=$(command -v cloudflared) access tcp --hostname ${HS_HOST} --url 127.0.0.1:18080
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now hs-tunel
for _ in $(seq 1 15); do (exec 3<>/dev/tcp/127.0.0.1/18080) 2>/dev/null && break; sleep 1; done

systemctl enable --now tailscaled
if ! tailscale status --json 2>/dev/null | grep -q '"BackendState": *"Running"'; then
  [ -n "$CHAVE" ] || { echo "o .env está sem SYNC_OUT_NODE_CHAVE (chave de uso único); gere outro zip no painel" >&2; exit 1; }
  tailscale up --login-server="$LOGIN_SERVER" --authkey="$CHAVE" --hostname="$NOME" \
    --advertise-tags=tag:residencial --accept-dns=false
fi

# cópia do .env SEM a chave (uso único, já consumida)
install -d -m 700 /etc/sync-out-node
( umask 077; printf 'SYNC_OUT_NODE_NOME=%s\nSYNC_OUT_HS_HOST=%s\nSYNC_OUT_SOCKS_PORTA=%s\nSYNC_OUT_URL=%s\n' \
    "$NOME" "$HS_HOST" "$PORT" "$SYNC_OUT_URL" > "$GUARDADO.tmp" ); mv -f "$GUARDADO.tmp" "$GUARDADO"; chmod 600 "$GUARDADO"

TSIP=""
for _ in $(seq 1 30); do
  TSIP="$(tailscale ip -4 2>/dev/null | head -n1 || true)"
  [ -n "$TSIP" ] && break
  sleep 2
done
[ -n "$TSIP" ] || { echo "tailscale sem IP" >&2; exit 1; }

# SOCKS5 só no IP tailscale, sem auth (a ACL do Headscale protege)
mkdir -p /etc/sing-box
cat > "$CONF" <<JSON
{
  "log": {"level": "warn"},
  "inbounds": [
    {"type": "socks", "tag": "in", "listen": "$TSIP", "listen_port": $PORT}
  ],
  "outbounds": [{"type": "direct", "tag": "direct"}]
}
JSON
sing-box check -c "$CONF"

cat > /etc/systemd/system/sing-box-residencial.service <<UNIT
[Unit]
Description=sing-box SOCKS5 residencial (somente tailnet)
After=network-online.target tailscaled.service
Wants=network-online.target tailscaled.service

[Service]
ExecStartPre=/bin/sh -c 'for i in \$(seq 1 60); do tailscale ip -4 | grep -q . && exit 0; sleep 2; done; exit 1'
ExecStart=/usr/bin/sing-box run -c $CONF
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
UNIT

systemctl disable --now sing-box.service 2>/dev/null || true
systemctl daemon-reload
systemctl enable sing-box-residencial.service
systemctl restart sing-box-residencial.service

echo "ok: SOCKS5 em $TSIP:$PORT (node $NOME)"
