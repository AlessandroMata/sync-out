#!/usr/bin/env bash
# Prepara um node como saída residencial do sync-out (Debian/Ubuntu).
# Uso: sudo ./node-residencial.sh <CHAVE> [HS_HOST]     (NOME opcional por variável de ambiente)
#      sudo ./node-residencial.sh desinstalar
# Também lê /etc/sync-out-node/env (NOME, CHAVE, HS_HOST) quando existe.
# Idempotente: pode rodar de novo sem efeitos colaterais.
set -euo pipefail

[ -f /etc/sync-out-node/env ] && . /etc/sync-out-node/env
ACAO=instalar
if [ "${1:-}" = desinstalar ]; then ACAO=desinstalar; shift; fi
AUTHKEY="${1:-${CHAVE:-}}"
NOME="${NOME:-$(hostname)}"
HS_HOST="${2:-${HS_HOST:-hs.originworks.com.br}}"   # Headscale publicado no túnel Cloudflare (TCP)
LOGIN_SERVER="http://127.0.0.1:18080"     # cloudflared access tcp local -> túnel -> Headscale
PORT="${PORTA_SOCKS:-1080}"
CONF=/etc/sing-box/config.json

[ "$(id -u)" -eq 0 ] || { echo "rode como root (sudo)" >&2; exit 1; }
mkdir -p /var/log
exec > >(tee -a /var/log/sync-out-node.log) 2>&1
echo "== sync-out-node $ACAO $(date)"

if [ "$ACAO" = desinstalar ]; then
  tailscale logout 2>/dev/null || true
  for u in hs-tunel sing-box-residencial; do
    systemctl disable --now "$u" 2>/dev/null || true
    rm -f "/etc/systemd/system/$u.service"
  done
  rm -f "$CONF"
  systemctl daemon-reload
  echo "ok: node removido (tailscale, cloudflared e sing-box continuam instalados)"
  exit 0
fi

[ -n "$AUTHKEY" ] || { echo "uso: $0 <CHAVE> [HS_HOST]" >&2; exit 1; }

# espera o lock do apt (o instalador .deb ainda pode estar rodando)
apt-get() { command apt-get -o DPkg::Lock::Timeout=600 "$@"; }
apt-get update -qq
apt-get install -y -qq curl ca-certificates gnupg

# tailscale
command -v tailscale >/dev/null || curl -fsSL https://tailscale.com/install.sh | sh

# sing-box (repositório oficial)
if ! command -v sing-box >/dev/null; then
  mkdir -p /etc/apt/keyrings
  curl -fsSL https://sing-box.app/gpg.key -o /etc/apt/keyrings/sagernet.asc
  chmod a+r /etc/apt/keyrings/sagernet.asc
  echo 'deb [arch=any signed-by=/etc/apt/keyrings/sagernet.asc] https://deb.sagernet.org/ * *' \
    > /etc/apt/sources.list.d/sagernet.list
  apt-get update -qq
  apt-get install -y -qq sing-box
fi

# cloudflared: abre o Headscale localmente (funciona atrás de CGNAT, só conexão de saída)
if ! command -v cloudflared >/dev/null; then
  mkdir -p --mode=0755 /usr/share/keyrings
  curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg -o /usr/share/keyrings/cloudflare-main.gpg
  echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' \
    > /etc/apt/sources.list.d/cloudflared.list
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
  tailscale up --login-server="$LOGIN_SERVER" --authkey="$AUTHKEY" --hostname="$NOME" \
    --advertise-tags=tag:residencial --accept-dns=false
fi

# espera o IP tailscale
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

# serviço próprio: espera o IP tailscale antes de subir e reinicia sempre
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

# o pacote traz sing-box.service genérico; usamos só o nosso
systemctl disable --now sing-box.service 2>/dev/null || true
systemctl daemon-reload
systemctl enable sing-box-residencial.service
systemctl restart sing-box-residencial.service

echo "ok: SOCKS5 em $TSIP:$PORT (node $NOME)"
