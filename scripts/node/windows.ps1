# SYNC_OUT_INSTALADOR windows
# Instalador do node residencial sync-out para Windows. Sem segredo: tudo vem do .env do node.
# Normalmente chamado pelo instalar.bat (duplo clique). Uso direto, como administrador:
#   powershell -ExecutionPolicy Bypass -File instalar.ps1 [caminho\do\.env]
#   powershell -ExecutionPolicy Bypass -File instalar.ps1 desinstalar
# Arquivo so com caracteres ASCII de proposito (PowerShell 5.1 le UTF-8 sem BOM como ANSI).
param([string]$Acao = '', [string]$Pasta = '', [string]$ArqEnv = '')
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
if ($Acao -ne '' -and $Acao -ne 'desinstalar') { $ArqEnv = $Acao; $Acao = '' }
if (-not $Pasta) { $Pasta = if ($PSScriptRoot) { $PSScriptRoot } else { (Get-Location).Path } }
$Dir = Join-Path $env:ProgramData 'sync-out-node'
New-Item -ItemType Directory -Force -Path $Dir | Out-Null
$Log = Join-Path $Dir 'instalador.log'
$Guardado = Join-Path $Dir 'node.env'
Start-Transcript -Path $Log -Append | Out-Null
$TS = 'C:\Program Files\Tailscale\tailscale.exe'
$Tarefas = @('sync-out-hs-tunel', 'sync-out-sing-box')

function Remover-Tarefas {
  foreach ($t in $Tarefas) {
    if (Get-ScheduledTask -TaskName $t -ErrorAction SilentlyContinue) {
      Stop-ScheduledTask -TaskName $t -ErrorAction SilentlyContinue
      Unregister-ScheduledTask -TaskName $t -Confirm:$false
    }
  }
  Get-Process -Name cloudflared, sing-box -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
}

function Achar-Exe($nome, $extras) {
  $c = Get-Command $nome -ErrorAction SilentlyContinue
  if ($c) { return $c.Source }
  foreach ($e in $extras) { if (Test-Path $e) { return $e } }
  return $null
}

function Registrar-Tarefa($nome, $exe, $argumentos) {
  $acao = New-ScheduledTaskAction -Execute $exe -Argument $argumentos
  $gatilho = New-ScheduledTaskTrigger -AtStartup
  $user = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
  $cfg = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable `
    -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit (New-TimeSpan -Seconds 0)
  Register-ScheduledTask -TaskName $nome -Action $acao -Trigger $gatilho -Principal $user -Settings $cfg -Force | Out-Null
  Start-ScheduledTask -TaskName $nome
}

function Ler-Env($arq) {
  $e = @{ SYNC_OUT_NODE_NOME = ''; SYNC_OUT_NODE_CHAVE = ''; SYNC_OUT_HS_HOST = ''; SYNC_OUT_SOCKS_PORTA = '1080'; SYNC_OUT_URL = '' }
  foreach ($l in (Get-Content -LiteralPath $arq)) {
    if ($l -match '^\s*(SYNC_OUT_[A-Z_]+)=(.*)$' -and $e.ContainsKey($Matches[1])) { $e[$Matches[1]] = $Matches[2].Trim().Trim('"') }
  }
  return $e
}

try {
  if ($Acao -eq 'desinstalar') {
    Remover-Tarefas
    if (Test-Path $TS) { & $TS logout 2>$null }
    Remove-Item -Recurse -Force (Join-Path $Dir 'sing-box') -ErrorAction SilentlyContinue
    Remove-Item -Force (Join-Path $Dir 'sing-box.json'), (Join-Path $Dir 'rodar-sing-box.ps1'), $Guardado -ErrorAction SilentlyContinue
    Write-Host 'Pronto: node removido (Tailscale e cloudflared continuam instalados).'
    Start-Sleep -Seconds 8
    return
  }

  # --- acha o .env
  if (-not $ArqEnv) {
    $c = @()
    $dl = Join-Path $env:USERPROFILE 'Downloads'
    foreach ($d in @($Pasta, $dl)) {
      $f = Join-Path $d '.env'
      if (Test-Path -LiteralPath $f) { $c += (Resolve-Path -LiteralPath $f).Path }
      $c += @(Get-ChildItem -Path $d -Filter 'sync-out-node-*.env' -File -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
    }
    $c = @($c | Sort-Object -Unique)
    if ($c.Count -eq 1) { $ArqEnv = $c[0] }
    elseif ($c.Count -gt 1) {
      Write-Host 'Varios arquivos .env encontrados:'
      for ($i = 0; $i -lt $c.Count; $i++) { Write-Host ("  {0}) {1}" -f ($i + 1), $c[$i]) }
      $n = [int](Read-Host 'Escolha o numero')
      if ($n -lt 1 -or $n -gt $c.Count) { throw 'Escolha invalida.' }
      $ArqEnv = $c[$n - 1]
    }
    elseif (Test-Path $Guardado) { $ArqEnv = $Guardado }
  }
  if (-not $ArqEnv -or -not (Test-Path -LiteralPath $ArqEnv)) { throw 'Nao achei o .env do node (baixe o zip no painel e deixe o .env na mesma pasta).' }
  $ArqEnv = (Resolve-Path -LiteralPath $ArqEnv).Path
  Write-Host "Usando $ArqEnv"
  $E = Ler-Env $ArqEnv
  $NOME = $E.SYNC_OUT_NODE_NOME; $CHAVE = $E.SYNC_OUT_NODE_CHAVE; $PORTA = $E.SYNC_OUT_SOCKS_PORTA; $URL = $E.SYNC_OUT_URL
  $HS_HOST = if ($E.SYNC_OUT_HS_HOST) { $E.SYNC_OUT_HS_HOST } else { 'hs.originworks.com.br' }
  if ($NOME -notmatch '^[a-z0-9]([a-z0-9-]{0,40}[a-z0-9])?$') { throw 'SYNC_OUT_NODE_NOME invalido no .env' }
  if ($CHAVE -notmatch '^[A-Za-z0-9_:.-]*$') { throw 'SYNC_OUT_NODE_CHAVE invalida no .env' }
  if ($HS_HOST -notmatch '^[A-Za-z0-9.-]+$') { throw 'SYNC_OUT_HS_HOST invalido no .env' }
  if ($PORTA -notmatch '^[0-9]{1,5}$') { throw 'SYNC_OUT_SOCKS_PORTA invalida no .env' }

  # --- usa a versao mais nova do instalador, se o servidor responder (senao segue com esta)
  if (-not $env:SYNC_OUT_ATUALIZADO -and $URL) {
    try {
      $t = Join-Path $env:TEMP ('sync-out-windows-' + [guid]::NewGuid().ToString('N') + '.ps1')
      Invoke-WebRequest -UseBasicParsing -TimeoutSec 15 "$URL/instalar/windows.ps1" -OutFile $t
      $txt = [IO.File]::ReadAllText($t)
      $erros = $null
      [void][Management.Automation.Language.Parser]::ParseFile($t, [ref]$null, [ref]$erros)
      if ($txt -match '(?m)^# SYNC_OUT_INSTALADOR' -and $erros.Count -eq 0) {
        Write-Host "Usando instalador atualizado de $URL"
        $env:SYNC_OUT_ATUALIZADO = '1'
        Stop-Transcript | Out-Null
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $t -ArqEnv $ArqEnv -Pasta $Pasta
        exit $LASTEXITCODE
      }
    } catch { Write-Host "Sem atualizacao ($($_.Exception.Message)); seguindo com este instalador." }
  }

  # 1) Tailscale
  if (-not (Test-Path $TS)) {
    Write-Host 'Instalando Tailscale...'
    if (Get-Command winget -ErrorAction SilentlyContinue) {
      winget install --id Tailscale.Tailscale -e --silent --accept-package-agreements --accept-source-agreements | Out-Null
    }
    if (-not (Test-Path $TS)) {
      $msi = Join-Path $env:TEMP 'tailscale.msi'
      Invoke-WebRequest -UseBasicParsing 'https://pkgs.tailscale.com/stable/tailscale-setup-latest-amd64.msi' -OutFile $msi
      Start-Process msiexec.exe -ArgumentList "/i `"$msi`" /quiet /norestart" -Wait
    }
  }
  if (-not (Test-Path $TS)) { throw 'Nao consegui instalar o Tailscale.' }
  Start-Service -Name Tailscale -ErrorAction SilentlyContinue

  # 2) cloudflared
  $cf = Achar-Exe 'cloudflared' @("${env:ProgramFiles(x86)}\cloudflared\cloudflared.exe", "$env:ProgramFiles\cloudflared\cloudflared.exe", (Join-Path $Dir 'cloudflared.exe'))
  if (-not $cf) {
    Write-Host 'Instalando cloudflared...'
    if (Get-Command winget -ErrorAction SilentlyContinue) {
      winget install --id Cloudflare.cloudflared -e --silent --accept-package-agreements --accept-source-agreements | Out-Null
    }
    $cf = Achar-Exe 'cloudflared' @("${env:ProgramFiles(x86)}\cloudflared\cloudflared.exe", "$env:ProgramFiles\cloudflared\cloudflared.exe")
  }
  if (-not $cf) {
    $cf = Join-Path $Dir 'cloudflared.exe'
    Invoke-WebRequest -UseBasicParsing 'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe' -OutFile $cf
  }

  # 3) sing-box (release oficial do GitHub)
  $sbDir = Join-Path $Dir 'sing-box'
  $sb = Join-Path $sbDir 'sing-box.exe'
  if (-not (Test-Path $sb)) {
    Write-Host 'Instalando sing-box...'
    $rel = Invoke-RestMethod -UseBasicParsing 'https://api.github.com/repos/SagerNet/sing-box/releases/latest'
    $asset = $rel.assets | Where-Object { $_.name -match 'windows-amd64\.zip$' } | Select-Object -First 1
    if (-not $asset) { throw 'Nao achei o sing-box para Windows.' }
    $zip = Join-Path $env:TEMP 'sing-box.zip'
    Invoke-WebRequest -UseBasicParsing $asset.browser_download_url -OutFile $zip
    $tmp = Join-Path $env:TEMP 'sing-box-extraido'
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    Expand-Archive -Path $zip -DestinationPath $tmp -Force
    New-Item -ItemType Directory -Force -Path $sbDir | Out-Null
    Get-ChildItem -Path $tmp -Recurse -Filter 'sing-box.exe' | Select-Object -First 1 | Copy-Item -Destination $sb -Force
  }

  # 4) tunel para o Headscale (sobe sozinho no boot)
  Remover-Tarefas
  Registrar-Tarefa 'sync-out-hs-tunel' $cf "access tcp --hostname $HS_HOST --url 127.0.0.1:18080"
  for ($i = 0; $i -lt 20; $i++) {
    if ((Test-NetConnection -ComputerName 127.0.0.1 -Port 18080 -WarningAction SilentlyContinue).TcpTestSucceeded) { break }
    Start-Sleep -Seconds 1
  }

  # 5) entra na rede com a chave (uso unico)
  $json = (& $TS status --json 2>$null) -join ''
  if ($json -notmatch '"BackendState"\s*:\s*"Running"') {
    if (-not $CHAVE) { throw 'O .env esta sem SYNC_OUT_NODE_CHAVE (uso unico); gere outro zip no painel.' }
    & $TS up --login-server=http://127.0.0.1:18080 --authkey=$CHAVE --hostname=$NOME --advertise-tags=tag:residencial --accept-dns=false --unattended
  }
  # copia do .env SEM a chave
  $linhas = "SYNC_OUT_NODE_NOME=$NOME", "SYNC_OUT_HS_HOST=$HS_HOST", "SYNC_OUT_SOCKS_PORTA=$PORTA", "SYNC_OUT_URL=$URL"
  [IO.File]::WriteAllText($Guardado, (($linhas -join "`r`n") + "`r`n"), (New-Object Text.UTF8Encoding $false))
  $ip = ''
  for ($i = 0; $i -lt 30 -and -not $ip; $i++) {
    $ip = ((& $TS ip -4 2>$null) | Select-Object -First 1)
    if (-not $ip) { Start-Sleep -Seconds 2 }
  }
  if (-not $ip) { throw 'O Tailscale nao recebeu IP.' }

  # 6) SOCKS5 so no IP do Tailscale
  $cfg = @"
{
  "log": {"level": "warn"},
  "inbounds": [{"type": "socks", "tag": "in", "listen": "$ip", "listen_port": $PORTA}],
  "outbounds": [{"type": "direct", "tag": "direct"}]
}
"@
  $cfgPath = Join-Path $Dir 'sing-box.json'
  [IO.File]::WriteAllText($cfgPath, $cfg, (New-Object Text.UTF8Encoding $false))
  & $sb check -c $cfgPath
  if ($LASTEXITCODE -ne 0) { throw 'Configuracao do sing-box invalida.' }
  $runner = Join-Path $Dir 'rodar-sing-box.ps1'
  $corpo = "for (`$i=0; `$i -lt 90; `$i++) { if (& '$TS' ip -4 2>`$null) { break }; Start-Sleep -Seconds 2 }`r`n& '$sb' run -c '$cfgPath'"
  [IO.File]::WriteAllText($runner, $corpo, (New-Object Text.UTF8Encoding $true))
  Registrar-Tarefa 'sync-out-sing-box' 'powershell.exe' "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$runner`""

  Write-Host "Pronto: SOCKS5 em ${ip}:$PORTA (node $NOME). O computador precisa ficar ligado e sem dormir."
  Start-Sleep -Seconds 8
}
catch {
  Write-Host "ERRO: $($_.Exception.Message)"
  Write-Host "Veja o registro em $Log"
  Start-Sleep -Seconds 30
}
finally {
  try { Stop-Transcript | Out-Null } catch {}
}
