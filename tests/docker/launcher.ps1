# Hosted Windows workers run Windows containers. Exercise the real CMD, archive
# and waf.exe with a stub for the Linux Docker Desktop command channel.
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') { exit 2 }
$env:USERPROFILE = Join-Path $env:RUNNER_TEMP 'test home'
$bin = Join-Path $env:USERPROFILE bin
New-Item -ItemType Directory -Path $bin -Force | Out-Null
$env:PATH = "$bin;$env:PATH"
Add-Type -OutputType ConsoleApplication -OutputAssembly "$bin\docker.exe" -TypeDefinition @'
using System;
public static class Fixture {
    public static int Main(string[] args) {
        switch (args[0]) {
            case "info": Console.WriteLine("linux"); break;
            case "context": Console.WriteLine("npipe:////./pipe/docker_engine"); break;
            case "compose":
                if (args[1]=="ps") Console.WriteLine(new string('a',64));
                else if (args[1]!="version") return 1;
                break;
            case "exec":
                Console.WriteLine("{\"Port\":9080,\"Message\":\"TEST-CONSOLE-OK\"}");
                break;
            default: return 1;
        }
        return 0;
    }
}
'@
$root = Join-Path $env:USERPROFILE '.qingdun-docker'
foreach ($attempt in 1,2) {
    $output = cmd.exe /d /c 'website\qingdun-docker.cmd <nul'
    if ($LASTEXITCODE -ne 0 -or "$output" -notmatch 'TEST-CONSOLE-OK') {
        Write-Output $output
        throw 'Windows launcher failed'
    }
    if ($attempt -eq 1) { Add-Content -LiteralPath "$root\.env" -Value '# preserve' }
}
if (-not (Select-String -LiteralPath "$root\.env" -SimpleMatch '# preserve')) { throw 'Settings lost' }
