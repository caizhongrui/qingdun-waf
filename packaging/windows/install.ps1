#Requires -RunAsAdministrator
$ErrorActionPreference = "Stop"
$dir = Join-Path $env:ProgramFiles "WAF"
$data = Join-Path $env:ProgramData "WAF"
$exe = Join-Path $dir "waf.exe"
function Install-QingdunUpdateTask {
    $script = Join-Path $dir 'update.ps1'
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'update.ps1') -Destination $script -Force
    $program = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    $action = New-ScheduledTaskAction -Execute $program -Argument ('-NoProfile -NonInteractive -File "{0}" -Scheduled' -f $script)
    $trigger = New-ScheduledTaskTrigger -Daily -At '03:00'
    Register-ScheduledTask -TaskName 'QingdunWAF-Update' -Action $action -Trigger $trigger -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
    Write-Host 'Automatic updates are optional. Enable them in the console or run update.ps1 manually.'
}
$old = Get-Service -Name QingdunWAF -ErrorAction SilentlyContinue
if ($old -and (Test-Path -LiteralPath $exe) -and (Test-Path -LiteralPath (Join-Path $data 'config.db'))) {
    if ($old.Status -ne 'Running') {throw 'Start the existing QingdunWAF service before upgrading.'}
    & (Join-Path $PSScriptRoot 'waf.exe') upgrade --from-installer
    if ($LASTEXITCODE -ne 0) {throw 'Qingdun upgrade failed.'}
    Install-QingdunUpdateTask
    return
}
if ($old -or (Test-Path $dir) -or (Test-Path $data)) {
    throw "Incomplete installation or existing data found. No changes made."
}
if (-not [Environment]::Is64BitOperatingSystem) {throw "Requires 64-bit Windows"}
New-Item -ItemType Directory -Path $dir | Out-Null
Copy-Item (Join-Path $PSScriptRoot 'waf.exe') $exe
New-Item -ItemType Directory -Path $data | Out-Null
& icacls.exe $data /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-19:(OI)(CI)F' | Out-Null
if ($LASTEXITCODE -ne 0) {throw "Data directory permissions not set."}
$binary = '"{0}" service -data "{1}" -bind 127.0.0.1' -f $exe,$data
$service = Invoke-CimMethod -ClassName Win32_Service -MethodName Create -Arguments @{
    Name = "QingdunWAF"; DisplayName = "Qingdun WAF"; PathName = $binary
    ServiceType = [byte]16; ErrorControl = [byte]1; StartMode = "Automatic"
    DesktopInteract = $false; StartName = "NT AUTHORITY\LocalService"
}
if ($service.ReturnValue -ne 0) {throw "Service registration failed, code $($service.ReturnValue)."}
Start-Service -Name QingdunWAF
Install-QingdunUpdateTask
$shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Qingdun WAF.lnk'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($shortcut)
$link.TargetPath = "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
$launcher = Join-Path $dir 'console.cmd'
Set-Content -Path $launcher -Encoding Ascii -Value @('@echo off', '"%ProgramFiles%\WAF\waf.exe" console -data "%ProgramData%\WAF"', 'pause')
$link.Arguments = '-NoProfile -Command "Start-Process -Verb RunAs -FilePath ''{0}''"' -f $launcher
$link.Save()
& $exe console -data $data
