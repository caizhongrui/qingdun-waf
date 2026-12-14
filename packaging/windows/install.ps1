#Requires -RunAsAdministrator
$ErrorActionPreference = "Stop"
$dir = Join-Path $env:ProgramFiles "WAF"
$data = Join-Path $env:ProgramData "WAF"
$exe = Join-Path $dir "waf.exe"
if ((Get-Service -Name QingdunWAF -ErrorAction SilentlyContinue) -or (Test-Path $dir) -or (Test-Path $data)) {
    throw "Existing installation or data found. No changes made."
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
$shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Qingdun WAF.lnk'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($shortcut)
$link.TargetPath = "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
$launcher = Join-Path $dir 'console.cmd'
Set-Content -Path $launcher -Encoding Ascii -Value @('@echo off', '"%ProgramFiles%\WAF\waf.exe" console -data "%ProgramData%\WAF"', 'pause')
$link.Arguments = '-NoProfile -Command "Start-Process -Verb RunAs -FilePath ''{0}''"' -f $launcher
$link.Save()
& $exe console -data $data
