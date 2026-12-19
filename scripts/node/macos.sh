#!/bin/bash
# SYNC_OUT_INSTALADOR macos
# Instalador do node residencial sync-out para macOS. Sem segredo: tudo vem do .env do node.
# Instalar: duplo clique em instalar.command (abre o Terminal) ou: bash instalar.command [caminho/do/.env]
# Desinstalar: bash instalar.command desinstalar
ACAO=instalar; ARQ=""
for a in "$@"; do if [ "$a" = desinstalar ]; then ACAO=desinstalar; else ARQ="$a"; fi; done
DIR="$(cd "$(dirname "$0")" && pwd)"
SELF="$DIR/$(basename "$0")"
[ "$(id -u)" -eq 0 ] || { echo "Vai pedir a senha do Mac (sudo)..."; exec sudo -E bash "$SELF" "$@"; }
set -u
D=/usr/local/sync-out-node
LOG=/var/log/sync-out-node.log
GUARDADO="$D/node.env"
mkdir -p "$D" /var/log
exec > >(tee -a "$LOG") 2>&1
echo "== sync-out-node $ACAO $(date)"
PLISTS="com.syncout.tailscaled com.syncout.hs-tunel com.syncout.sing-box"

if [ "$ACAO" = desinstalar ]; then
  command -v tailscale >/dev/null && tailscale logout 2>/dev/null
  for p in $PLISTS; do
    launchctl bootout system "/Library/LaunchDaemons/$p.plist" 2>/dev/null
    rm -f "/Library/LaunchDaemons/$p.plist"
  done
  rm -rf "$D"
  echo "Pronto: node removido (os programas instalados continuam no Mac)."
  exit 0
fi

# ---- acha e lê o .env
DONO="${SUDO_USER:-}"
H=""; [ -n "$DONO" ] && H="/Users/$DONO"
ENVF=""
if [ -n "$ARQ" ]; then
  [ -f "$ARQ" ] || { echo "ERRO: arquivo não encontrado: $ARQ"; exit 1; }
  ENVF="$(cd "$(dirname "$ARQ")" && pwd)/$(basename "$ARQ")"
else
  c=()
  for f in "$DIR/.env" "$DIR"/sync-out-node-*.env "$H"/Downloads/sync-out-node-*.env; do [ -f "$f" ] && c+=("$f"); done
  if [ "${#c[@]}" -eq 1 ]; then ENVF="${c[0]}"
  elif [ "${#c[@]}" -gt 1 ]; then
    echo "Vários arquivos .env encontrados:"; i=1; for f in "${c[@]}"; do echo "  $i) $f"; i=$((i+1)); done
    [ -r /dev/tty ] || { echo "ERRO: passe o caminho do .env como argumento."; exit 1; }
    printf "Escolha o número: "; read -r n </dev/tty
    ENVF="${c[$((n-1))]:-}"; [ -n "$ENVF" ] || { echo "ERRO: escolha inválida."; exit 1; }
  elif [ -f "$GUARDADO" ]; then ENVF="$GUARDADO"
  fi
fi
[ -n "$ENVF" ] || { echo "ERRO: não achei o .env do node (baixe o zip no painel e deixe o .env na mesma pasta)."; exit 1; }
echo "usando $ENVF"
SYNC_OUT_NODE_NOME=""; SYNC_OUT_NODE_CHAVE=""; SYNC_OUT_HS_HOST=""; SYNC_OUT_SOCKS_PORTA=1080; SYNC_OUT_URL=""
while IFS= read -r l || [ -n "$l" ]; do
  l="${l%$'\r'}"
  case "$l" in
    SYNC_OUT_NODE_NOME=*|SYNC_OUT_NODE_CHAVE=*|SYNC_OUT_HS_HOST=*|SYNC_OUT_SOCKS_PORTA=*|SYNC_OUT_URL=*)
      v="${l#*=}"; v="${v#\"}"; v="${v%\"}"; printf -v "${l%%=*}" '%s' "$v" ;;
  esac
done < "$ENVF"
NOME="$SYNC_OUT_NODE_NOME"; CHAVE="$SYNC_OUT_NODE_CHAVE"; HS_HOST="${SYNC_OUT_HS_HOST:-hs.originworks.com.br}"; PORTA="$SYNC_OUT_SOCKS_PORTA"
[[ "$NOME" =~ ^[a-z0-9]([a-z0-9-]{0,40}[a-z0-9])?$ ]] || { echo "ERRO: SYNC_OUT_NODE_NOME inválido no .env"; exit 1; }
[[ "$CHAVE" =~ ^[A-Za-z0-9_:.-]*$ ]] || { echo "ERRO: SYNC_OUT_NODE_CHAVE inválida no .env"; exit 1; }
[[ "$HS_HOST" =~ ^[A-Za-z0-9.-]+$ ]] || { echo "ERRO: SYNC_OUT_HS_HOST inválido no .env"; exit 1; }
[[ "$PORTA" =~ ^[0-9]{1,5}$ ]] || { echo "ERRO: SYNC_OUT_SOCKS_PORTA inválida no .env"; exit 1; }

# ---- usa a versão mais nova do instalador, se o servidor responder (senão segue com esta)
if [ -z "${SYNC_OUT_ATUALIZADO:-}" ] && [ -n "$SYNC_OUT_URL" ]; then
  T="$(mktemp /tmp/sync-out-macos.XXXXXX)"
  if curl -fsSL -m 15 "$SYNC_OUT_URL/instalar/macos.sh" -o "$T" 2>/dev/null && bash -n "$T" 2>/dev/null && grep -q '^# SYNC_OUT_INSTALADOR' "$T"; then
    echo "usando instalador atualizado de $SYNC_OUT_URL"
    SYNC_OUT_ATUALIZADO=1 exec bash "$T" "$ENVF"
  fi
  rm -f "$T"
fi

ARQM=amd64; [ "$(uname -m)" = arm64 ] && ARQM=arm64
BREW=""
for b in /opt/homebrew/bin/brew /usr/local/bin/brew; do [ -x "$b" ] && BREW="$b" && break; done

baixar() { curl -fsSL "$1" -o "$2"; }
ultimo() { # repo do GitHub -> última versão sem "v"
  curl -fsSL "https://api.github.com/repos/$1/releases/latest" | sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n1
}
bin() { # nome -> caminho
  for c in "$D/bin/$1" "/opt/homebrew/bin/$1" "/usr/local/bin/$1"; do [ -x "$c" ] && { echo "$c"; return 0; }; done
  return 1
}

mkdir -p "$D/bin"
if [ -n "$BREW" ] && [ -n "$DONO" ]; then
  for pkg in tailscale cloudflared sing-box; do
    bin "$pkg" >/dev/null || sudo -u "$DONO" "$BREW" install "$pkg" || true
  done
fi
if ! bin cloudflared >/dev/null; then
  baixar "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-darwin-$ARQM.tgz" /tmp/cf.tgz &&
    tar -xzf /tmp/cf.tgz -C "$D/bin" cloudflared && chmod +x "$D/bin/cloudflared"
fi
if ! bin sing-box >/dev/null; then
  V="$(ultimo SagerNet/sing-box)"
  baixar "https://github.com/SagerNet/sing-box/releases/download/v$V/sing-box-$V-darwin-$ARQM.tar.gz" /tmp/sb.tgz &&
    tar -xzf /tmp/sb.tgz -C /tmp && cp "/tmp/sing-box-$V-darwin-$ARQM/sing-box" "$D/bin/sing-box" && chmod +x "$D/bin/sing-box"
fi
TS="$(bin tailscale || true)"; TSD="$(bin tailscaled || true)"; CF="$(bin cloudflared || true)"; SB="$(bin sing-box || true)"
if [ -z "$TS" ] || [ -z "$TSD" ]; then
  echo "ERRO: instale o Homebrew (https://brew.sh) e rode este arquivo de novo: o Tailscale só vem por lá."
  exit 1
fi
[ -n "$CF" ] && [ -n "$SB" ] || { echo "ERRO: não consegui instalar cloudflared/sing-box (veja $LOG)"; exit 1; }

daemon() { # label comando...
  local label="$1"; shift
  local args=""; for a in "$@"; do args="$args<string>$a</string>"; done
  cat > "/Library/LaunchDaemons/$label.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$label</string>
<key>ProgramArguments</key><array>$args</array>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
<key>StandardErrorPath</key><string>/var/log/$label.log</string>
</dict></plist>
PL
  chmod 644 "/Library/LaunchDaemons/$label.plist"
  launchctl bootout system "/Library/LaunchDaemons/$label.plist" 2>/dev/null
  launchctl bootstrap system "/Library/LaunchDaemons/$label.plist"
}

daemon com.syncout.tailscaled "$TSD"
daemon com.syncout.hs-tunel "$CF" access tcp --hostname "$HS_HOST" --url 127.0.0.1:18080
for _ in $(seq 1 20); do (exec 3<>/dev/tcp/127.0.0.1/18080) 2>/dev/null && break; sleep 1; done
for _ in $(seq 1 15); do [ -S /var/run/tailscaled.socket ] && break; sleep 1; done

if ! "$TS" status 2>/dev/null | grep -q '^100\.'; then
  [ -n "$CHAVE" ] || { echo "ERRO: o .env está sem SYNC_OUT_NODE_CHAVE (uso único); gere outro zip no painel."; exit 1; }
  "$TS" up --login-server=http://127.0.0.1:18080 --authkey="$CHAVE" --hostname="$NOME" \
    --advertise-tags=tag:residencial --accept-dns=false
fi

# cópia do .env SEM a chave (uso único, já consumida)
( umask 077; printf 'SYNC_OUT_NODE_NOME=%s\nSYNC_OUT_HS_HOST=%s\nSYNC_OUT_SOCKS_PORTA=%s\nSYNC_OUT_URL=%s\n' \
    "$NOME" "$HS_HOST" "$PORTA" "$SYNC_OUT_URL" > "$GUARDADO.tmp" ); mv -f "$GUARDADO.tmp" "$GUARDADO"; chmod 600 "$GUARDADO"

TSIP=""
for _ in $(seq 1 30); do TSIP="$("$TS" ip -4 2>/dev/null | head -n1)"; [ -n "$TSIP" ] && break; sleep 2; done
[ -n "$TSIP" ] || { echo "ERRO: tailscale sem IP (veja $LOG)"; exit 1; }

cat > "$D/sing-box.json" <<JSON
{
  "log": {"level": "warn"},
  "inbounds": [{"type": "socks", "tag": "in", "listen": "$TSIP", "listen_port": $PORTA}],
  "outbounds": [{"type": "direct", "tag": "direct"}]
}
JSON
"$SB" check -c "$D/sing-box.json" || exit 1
daemon com.syncout.sing-box /bin/sh -c "until $TS ip -4 | grep -q .; do sleep 2; done; exec $SB run -c $D/sing-box.json"

echo "Pronto: SOCKS5 em $TSIP:$PORTA (node $NOME)."
echo "Atenção: o Mac precisa ficar ligado e sem dormir para funcionar como saída."
if [ -r /dev/tty ]; then
  printf "Impedir que o Mac durma na tomada (pmset -c sleep 0)? [s/N] "
  read -r R </dev/tty
  case "$R" in s|S|sim|Sim) pmset -c sleep 0 && echo "Ok: não dorme mais ligado na tomada." ;; esac
fi
