@echo off
setlocal
chcp 65001 >nul
set "COMPOSE_FILE="
set "COMPOSE_PROJECT_NAME="
set "COMPOSE_ENV_FILES="
set "COMPOSE_DISABLE_ENV_FILE="
set "QD_IMAGE="
set "QD_NETWORK="
set "QD_EXTERNAL_NETWORK="
cd /d "%USERPROFILE%" || exit /b 1
docker.exe compose version >nul 2>&1
if errorlevel 1 (
    echo 请先安装并启动带有 Docker Compose v2 的 Docker Desktop。
    goto failed
)
docker.exe info --format "{{.OSType}}" 2>nul | findstr /ix linux >nul
if errorlevel 1 (
    echo 请确认 Docker Desktop 已启动，并使用 Linux 容器。
    goto failed
)

powershell.exe -NoLogo -NoProfile -NonInteractive -Command ^
  "$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue';" ^
  "$url = 'https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev/qingdun-waf.zip';" ^
  "$digest = 'b14d4cb9924104df47d9da71c0f39c6e85386f6f8f5e03a3bd636ad16fbb92b6';" ^
  "$root = Join-Path $env:USERPROFILE '.qingdun-docker';" ^
  "if (-not (Test-Path -LiteralPath $root)) {" ^
  "  $tmp = Join-Path $env:USERPROFILE ('.qingdun-install.' + [guid]::NewGuid());" ^
  "  [IO.Directory]::CreateDirectory($tmp) | Out-Null;" ^
  "  try {" ^
  "    $zip = Join-Path $tmp 'bundle.zip';" ^
  "    Write-Host '正在下载轻盾 v0.2-dev 免安装包（58.9 MiB）…';" ^
  "    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12;" ^
  "    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $zip -TimeoutSec 600;" ^
  "    if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $digest) { throw '安装包 SHA-256 校验失败，已停止。' };" ^
  "    Write-Host '校验通过，正在准备 Docker 文件…';" ^
  "    Add-Type -AssemblyName System.IO.Compression.FileSystem;" ^
  "    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $tmp);" ^
  "    $src = Join-Path $tmp 'qingdun';" ^
  "    Set-Content -LiteralPath (Join-Path $src '.env') -Encoding Ascii -Value @('COMPOSE_PROJECT_NAME=qingdun-docker','QD_NETWORK=qingdun-docker-apps','QD_IMAGE=qingdun-docker:0.2-dev');" ^
  "    Set-Content -LiteralPath (Join-Path $src '.bundle-sha256') -Encoding Ascii -Value $digest;" ^
  "    [IO.Directory]::Move($src, $root);" ^
  "  } finally { Remove-Item -LiteralPath $tmp -Force -Recurse }" ^
  "};" ^
  "if (((Get-Item -Force -LiteralPath $root).Attributes -band [IO.FileAttributes]::ReparsePoint) -or (Get-Content -LiteralPath (Join-Path $root '.bundle-sha256') -Raw).Trim() -ne $digest) { throw '安装目录与当前版本不符，未覆盖已有文件。' };" ^
  "foreach ($file in 'compose.yaml','.env','waf.exe') { if (-not (Test-Path -LiteralPath (Join-Path $root $file) -PathType Leaf)) { throw '轻盾安装目录不完整。' } }"
if errorlevel 1 goto failed
cd /d "%USERPROFILE%\.qingdun-docker" || goto failed
set "COMPOSE_PROJECT_NAME=qingdun-docker"
set "COMPOSE_FILE=%CD%\compose.yaml"
echo 默认管理端口 9090，请仅允许可信设备访问。原有 80 和 443 保持不变。
".\waf.exe" docker-console
if errorlevel 1 goto failed
exit /b 0

:failed
echo 未能启动轻盾，请检查上面的提示。
pause
exit /b 1
