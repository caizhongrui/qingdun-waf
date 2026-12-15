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
set "QD_COMPOSE_MODE=plugin"
powershell.exe -NoLogo -NoProfile -NonInteractive -Command ^
  "$pattern = '^(Docker Compose version )?v?([2-9]|[1-9][0-9]+)\.[0-9]+\.[0-9]+([-+][a-zA-Z0-9.+_-]+)?$';" ^
  "if (!(Get-Command docker.exe -CommandType Application -ErrorAction SilentlyContinue)) { Write-Host '请先安装并启动 Docker。'; exit 1 };" ^
  "$v = docker.exe compose version --short 2>$null;" ^
  "if (!$LASTEXITCODE -and $v -cmatch $pattern) { exit 0 };" ^
  "if (Get-Command docker-compose.exe -CommandType Application -ErrorAction SilentlyContinue) {" ^
  "  $v = docker-compose.exe version --short 2>$null;" ^
  "  if (!$LASTEXITCODE -and $v -cmatch $pattern) { exit 10 }" ^
  "};" ^
  "Write-Host '未检测到可用的 Docker Compose v2 或更高版本。请检查 docker compose version 或 docker-compose version。'; exit 1"
if "%errorlevel%"=="10" (
    set "QD_COMPOSE_MODE=standalone"
    echo 已识别独立版 Docker Compose，将使用 docker-compose。
) else if errorlevel 1 goto failed
docker.exe info --format "{{.OSType}}" 2>nul | findstr /ix linux >nul
if errorlevel 1 (
    echo 请确认 Docker Desktop 已启动，并使用 Linux 容器。
    goto failed
)

powershell.exe -NoLogo -NoProfile -NonInteractive -Command ^
  "$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue';" ^
  "$url = 'https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf.zip';" ^
  "$digest = 'e8367c87862eef3ddc038fb5ed80635ae2ad53394ea67da4fc7f688b00e86210';" ^
  "$root = Join-Path $env:USERPROFILE '.qingdun-docker';" ^
  "$exists = Test-Path -LiteralPath $root; $upgrade = $false; $release = 'v0.2-dev.5';" ^
  "if ($exists) {" ^
  "  if ((Get-Item -Force -LiteralPath $root).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '安装目录无效。' };" ^
  "  $installed = (Get-Content -LiteralPath (Join-Path $root '.bundle-sha256') -Raw).Trim();" ^
  "  if ($installed -notmatch '^[a-f0-9]{64}$') { throw '无法识别安装记录。' };" ^
  "  if ($installed -ne $digest) {" ^
  "    $choice = $env:QD_UPGRADE;" ^
  "    if (!$choice -and ![Console]::IsInputRedirected) { [Console]::Write('官网版本 ' + $release + '。是否原地升级？将短暂重启轻盾，保留端口和数据。[y/N] '); $choice = [Console]::ReadLine() };" ^
  "    $upgrade = $choice -in '1','y','yes','是';" ^
  "  }" ^
  "};" ^
  "if (!$exists -or $upgrade) {" ^
  "  $tmp = Join-Path $env:USERPROFILE ('.qingdun-install.' + [guid]::NewGuid());" ^
  "  [IO.Directory]::CreateDirectory($tmp) | Out-Null;" ^
  "  try {" ^
  "    $zip = Join-Path $tmp 'bundle.zip';" ^
  "    Write-Host '准备下载轻盾 v0.2-dev.5 免安装包（59.5 MiB）…';" ^
  "    $mode = $env:QD_GITHUB_PROXY; $bytes = 62432809;" ^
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
  "    Set-Content -LiteralPath (Join-Path $src '.env') -Encoding Ascii -Value @('COMPOSE_PROJECT_NAME=qingdun-docker','QD_NETWORK=qingdun-docker-apps','QD_IMAGE=qingdun-docker:0.2-dev.5');" ^
  "    Set-Content -LiteralPath (Join-Path $src '.bundle-sha256') -Encoding Ascii -Value $digest;" ^
  "    if ($upgrade) {" ^
  "      & (Join-Path $src 'waf.exe') upgrade --docker --bundle $zip --sha256 $digest;" ^
  "      if ($LASTEXITCODE) { throw '升级未完成，请检查上方提示。' }" ^
  "    } else { [IO.Directory]::Move($src, $root) };" ^
  "  } finally { Remove-Item -LiteralPath $tmp -Force -Recurse }" ^
  "};" ^
  "$installed = (Get-Content -LiteralPath (Join-Path $root '.bundle-sha256') -Raw).Trim();" ^
  "if ($installed -notmatch '^[a-f0-9]{64}$') { throw '无法识别安装记录。' };" ^
  "foreach ($file in 'compose.yaml','.env','waf.exe') { if (-not (Test-Path -LiteralPath (Join-Path $root $file) -PathType Leaf)) { throw '轻盾安装目录不完整。' } }"
if errorlevel 1 goto failed
set "QD_GITHUB_PROXY="
cd /d "%USERPROFILE%\.qingdun-docker" || goto failed
set "COMPOSE_PROJECT_NAME=qingdun-docker"
set "COMPOSE_FILE=%CD%\compose.yaml"
echo 管理端口请仅允许可信设备访问。原有 80 和 443 保持不变。
powershell.exe -NoLogo -NoProfile -NonInteractive -Command ^
  "$ErrorActionPreference = 'Stop';" ^
  "$endpoint = $env:DOCKER_HOST;" ^
  "if (!$endpoint -or $env:DOCKER_CONTEXT) {" ^
  "  $endpoint = docker.exe context inspect --format '{{.Endpoints.docker.Host}}';" ^
  "  if ($LASTEXITCODE) { throw '无法查询本机 Docker。' }" ^
  "};" ^
  "if ($endpoint -notmatch '^(unix:///|npipe:////\./pipe/)') { throw '请使用本机 Docker。' };" ^
  "$file = Join-Path $PWD '.env';" ^
  "if ((Get-Item -Force -LiteralPath $file).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '配置文件 .env 不能是链接。' };" ^
  "$lines = [IO.File]::ReadAllLines($file);" ^
  "function SavedPort($key,$defaultPort) {" ^
  "  $value = '';" ^
  "  foreach ($line in $lines) {" ^
  "    if ($line -cmatch ('^\s*(export\s+)?' + $key + '\s*=\s*(.*)$')) { $value = ($Matches[2] -replace '\s+#.*$','').Trim().Trim([char[]]@(34,39)) }" ^
  "  };" ^
  "  if ($value) { return $value }; return $defaultPort" ^
  "};" ^
  "function ValidPort($port) { return ($port -match '^[1-9][0-9]{0,4}$' -and [int]$port -le 65535) };" ^
  "function ChoosePort($label,$current,$other,$suggestion,$key) {" ^
  "  if ([int]$current -ge $suggestion -and [int]$current -lt 65535) { $suggestion = [int]$current + 1 };" ^
  "  while ($suggestion -eq $current -or $suggestion -eq $other) { $suggestion++; if ($suggestion -gt 65535) { $suggestion = 19090 } };" ^
  "  Write-Host ($label + ' ' + $current + ' 已被占用。');" ^
  "  if ([Console]::IsInputRedirected -or [Console]::IsOutputRedirected) { throw ('请指定新的' + $label + '后重试，例如 set ' + $key + '=' + $suggestion + '，再运行 qingdun-docker.cmd。') };" ^
  "  while ($true) {" ^
  "    [Console]::Write('输入新的' + $label + '，回车使用 ' + $suggestion + '，输入 q 退出：');" ^
  "    $reply = [Console]::ReadLine();" ^
  "    if ($null -eq $reply -or $reply -eq 'q') { exit 1 };" ^
  "    if (!$reply) { $reply = [string]$suggestion };" ^
  "    if (!(ValidPort $reply)) { Write-Host '请输入 1 到 65535 之间的整数。' }" ^
  "    elseif ($reply -eq $current -or $reply -eq $other) { Write-Host '该端口已占用或与另一端口重复，请换一个。' }" ^
  "    elseif ($key -eq 'QD_ADMIN_PORT' -and $reply -in '9080','8443') { Write-Host '容器内已使用 9080 和 8443，请换一个管理端口。' }" ^
  "    else { return $reply }" ^
  "  }" ^
  "};" ^
  "$oldAdmin = SavedPort 'QD_ADMIN_PORT' '9090'; $oldCheck = SavedPort 'QD_CHECK_PORT' '9080';" ^
  "if (!$env:QD_ADMIN_PORT) { $env:QD_ADMIN_PORT = $oldAdmin };" ^
  "if (!$env:QD_CHECK_PORT) { $env:QD_CHECK_PORT = $oldCheck };" ^
  "if (!(ValidPort $env:QD_ADMIN_PORT)) { throw '管理端口 QD_ADMIN_PORT 需为 1 到 65535 之间的整数。' };" ^
  "if (!(ValidPort $env:QD_CHECK_PORT)) { throw '检测端口 QD_CHECK_PORT 需为 1 到 65535 之间的整数。' };" ^
  "if ($env:QD_ADMIN_PORT -in '9080','8443') { throw '管理端口不能使用容器内的 9080 或 8443。' };" ^
  "if ($env:QD_ADMIN_PORT -eq $env:QD_CHECK_PORT) { throw '管理端口和检测端口不能相同。' };" ^
  "$cli = 'docker.exe'; $prefix = @('compose');" ^
  "if ($env:QD_COMPOSE_MODE -eq 'standalone') { $cli = 'docker-compose.exe'; $prefix = @() };" ^
  "$running = & $cli @prefix ps --status running -q waf;" ^
  "if ($LASTEXITCODE) { throw '无法查询轻盾容器，请检查 Docker 和 .env。' };" ^
  "if ($running) { Write-Host '轻盾已在运行，沿用现有端口。'; exit 0 };" ^
  "$build = '--build';" ^
  "while ($true) {" ^
  "  $admin = $env:QD_ADMIN_PORT; $check = $env:QD_CHECK_PORT;" ^
  "  Write-Host ('正在启动轻盾，管理端口 ' + $admin + '，本机检测端口 ' + $check + '…');" ^
  "  $ErrorActionPreference = 'Continue';" ^
  "  $report = @(& $cli @prefix up -d $build waf 2>&1 | ForEach-Object { $_.ToString() });" ^
  "  $rc = $LASTEXITCODE; $ErrorActionPreference = 'Stop';" ^
  "  if (!$rc) { break };" ^
  "  $conflict = $report -match 'port is already allocated|address already in use|ports are not available|forbidden by its access permissions';" ^
  "  if ($conflict -match ('[: ]' + $admin + '([^0-9]|$)')) { $env:QD_ADMIN_PORT = ChoosePort '管理端口' $admin $check 19090 'QD_ADMIN_PORT' }" ^
  "  elseif ($conflict -match ('[: ]' + $check + '([^0-9]|$)')) { $env:QD_CHECK_PORT = ChoosePort '检测端口' $check $admin 19080 'QD_CHECK_PORT' }" ^
  "  else { $report | Out-Host; throw '启动失败，请检查上方 Docker 错误。' };" ^
  "  $build = '--no-build'" ^
  "};" ^
  "if ($admin -ne $oldAdmin -or $check -ne $oldCheck) {" ^
  "  if ($admin -ne $oldAdmin) { $lines = @($lines -cnotmatch '^\s*(export\s+)?QD_ADMIN_PORT\s*=') + ('QD_ADMIN_PORT=' + $admin) };" ^
  "  if ($check -ne $oldCheck) { $lines = @($lines -cnotmatch '^\s*(export\s+)?QD_CHECK_PORT\s*=') + ('QD_CHECK_PORT=' + $check) };" ^
  "  $tmp = $file + '.' + [guid]::NewGuid();" ^
  "  try { [IO.File]::WriteAllLines($tmp,$lines,[Text.UTF8Encoding]::new($false)); [IO.File]::Replace($tmp,$file,($tmp + '.bak')); [IO.File]::Delete($tmp + '.bak') }" ^
  "  finally { [IO.File]::Delete($tmp) };" ^
  "  Write-Host '新端口已保存，下次启动将自动沿用。'" ^
  "}"
if errorlevel 1 goto failed
set "QD_ADMIN_PORT="
set "QD_CHECK_PORT="
echo 以后获取新登录码，在这台服务器的任意目录执行以下命令即可。
echo docker exec -it qingdun-docker-waf-1 waf console
".\waf.exe" docker-console
if errorlevel 1 goto failed
exit /b 0

:failed
echo 未能启动轻盾，请检查上面的提示。
pause
exit /b 1
