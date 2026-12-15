#Requires -RunAsAdministrator
param([switch]$Scheduled)
$ErrorActionPreference = 'Stop'
# A running Windows executable cannot be replaced in place. Always start
# the worker from a separate path inside the protected installation folder.
$dir = Join-Path $env:ProgramFiles 'WAF'
$worker = Join-Path $dir ('upgrade-' + [guid]::NewGuid() + '.exe')
try {
    Copy-Item -LiteralPath (Join-Path $dir 'waf.exe') -Destination $worker
    if ($Scheduled) { & $worker upgrade --scheduled } else { & $worker upgrade }
    if ($LASTEXITCODE -ne 0) { throw 'Qingdun upgrade failed. Check the backup and service status.' }
} finally {
    if (Test-Path -LiteralPath $worker) { Remove-Item -LiteralPath $worker -Force }
}
