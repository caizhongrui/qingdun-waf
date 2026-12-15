@echo off
setlocal DisableDelayedExpansion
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
  "    Write-Host '准备下载轻盾 v0.2-dev 免安装包（58.9 MiB）…';" ^
  "    $mode = $env:QD_GITHUB_PROXY; $bytes = 61783867;" ^
  "    if (!$mode -and ![Console]::IsInputRedirected -and ![Console]::IsOutputRedirected) {" ^
  "      Write-Host '加速仅用于下载公开安装包，先试 gh-proxy.com，再试 ghproxy.net，连接失败后回到 GitHub。';" ^
  "      [Console]::Write('是否使用第三方 GitHub 代理加速下载？[y/N] '); $mode = [Console]::ReadLine();" ^
  "    };" ^
  "    $sources = @($url,$url,$url,$url);" ^
  "    if ($mode -in '1','y','yes','是') { $sources[0] = 'https://gh-proxy.com/' + $url; $sources[1] = 'https://ghproxy.net/' + $url };" ^
  "    $curl = Join-Path $env:SystemRoot 'System32\curl.exe';" ^
  "    if (Test-Path -LiteralPath $curl) {" ^
  "      $part = Join-Path $env:USERPROFILE ('.qingdun-' + $digest + '.zip.part');" ^
  "      if (Test-Path -LiteralPath $part) {" ^
  "        if ((Get-Item -LiteralPath $part -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '下载缓存不能是符号链接。' };" ^
  "        [IO.File]::Move($part,$zip);" ^
  "      };" ^
  "      try {" ^
  "        for ($i=1; $i -le 4; $i++) {" ^
  "          if (Test-Path -LiteralPath $zip) {" ^
  "            $size = (Get-Item -LiteralPath $zip).Length; if ($size -ge $bytes) { break };" ^
  "            Write-Host ('继续下载，已完成 ' + [Math]::Floor($size / 1MB) + ' MiB');" ^
  "          };" ^
  "          $src = $sources[$i-1]; Write-Host ('下载来源 · ' + ([uri]$src).Host);" ^
  "          $status = & $curl -q --globoff --http1.1 --proto '=https' --proto-redir '=https' -fL --progress-bar --connect-timeout 15 --speed-limit 1024 --speed-time 90 --max-time 3600 --max-filesize $bytes -w '%%{http_code}' -C - -o $zip $src;" ^
  "          $rc = $LASTEXITCODE; if ($rc -eq 0) { break };" ^
  "          if (($rc -eq 33) -or ($rc -eq 22 -and $status -eq '416')) {" ^
  "            if ($src -eq $url) { Write-Host '下载源不支持续传，将重新下载。'; [IO.File]::Delete($zip) };" ^
  "          } elseif ($src -eq $url -and $rc -notin 5,6,7,16,18,28,35,52,55,56,92 -and !($rc -eq 22 -and $status -match '^(408|429|5..)$')) { throw '下载失败，请检查网络，或使用离线包。' };" ^
  "          if ($i -eq 4) { throw '下载多次中断。请重试，或使用离线包。' };" ^
  "          Write-Host '下载中断，正在重试…'; Start-Sleep -Seconds $i;" ^
  "        }" ^
  "      } catch {" ^
  "        if (Test-Path -LiteralPath $zip) { [IO.File]::Move($zip,$part); Write-Host '已保留下载进度。重新运行即可续传。' }; throw;" ^
  "      }" ^
  "    } else {" ^
  "      [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12;" ^
  "      foreach ($src in ($sources | Select-Object -Unique)) {" ^
  "        try { Invoke-WebRequest -UseBasicParsing -Uri $src -OutFile $zip -TimeoutSec 3600; break } catch { if ($src -eq $url) { throw } }" ^
  "      };" ^
  "    };" ^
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
set "QD_GITHUB_PROXY="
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
