@echo off
rem SYNC_OUT_INSTALADOR windows (instalar.bat)
rem Duplo clique para instalar (pede permissao de administrador). Desinstalar: instalar.bat desinstalar
rem Sem segredo: o .env do node fica na mesma pasta. Usa instalar.ps1 desta pasta; se nao houver, baixa do servidor.
net session >nul 2>&1
if errorlevel 1 (
  powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -ArgumentList '%* ' -Verb RunAs"
  exit /b
)
set "SCRIPT=%~dp0instalar.ps1"
if exist "%SCRIPT%" goto rodar
set "URL=https://sync-out.originworks.com.br"
if exist "%~dp0.env" for /f "usebackq tokens=1,* delims==" %%a in (`findstr /b "SYNC_OUT_URL=" "%~dp0.env"`) do set "URL=%%b"
set "SCRIPT=%TEMP%\sync-out-windows-%RANDOM%.ps1"
powershell -NoProfile -Command "Invoke-WebRequest -UseBasicParsing '%URL%/instalar/windows.ps1' -OutFile '%SCRIPT%'"
if errorlevel 1 goto falhou
:rodar
powershell -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT%" -Pasta "%~dp0." %*
exit /b
:falhou
echo Nao consegui baixar o instalador de %URL%
pause
exit /b 1
