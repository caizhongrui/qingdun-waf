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
using System.IO;
public static class Fixture {
    public static int Main(string[] args) {
        bool standalone = Path.GetFileName(Environment.GetCommandLineArgs()[0]) == "docker-compose.exe";
        if (standalone) {
            var prefixed = new string[args.Length+1];
            prefixed[0] = "compose";
            args.CopyTo(prefixed, 1);
            args = prefixed;
        }
        switch (args[0]) {
            case "info": Console.WriteLine("linux"); break;
            case "context": Console.WriteLine("npipe:////./pipe/docker_engine"); break;
            case "compose":
                if (!standalone && Environment.GetEnvironmentVariable("NO_PLUGIN") == "1") return 1;
                if (args[1]=="version") {
                    Console.WriteLine(standalone ? Environment.GetEnvironmentVariable("STANDALONE_VERSION") : "2.40.2-desktop.1");
                    break;
                }
                if (args[1]=="ps") {
                    if (File.Exists("running.test")) Console.WriteLine(new string('a',64));
                } else if (args[1]=="up") {
                    if (File.Exists("running.test")) return 2;
                    if (Environment.GetEnvironmentVariable("QD_ADMIN_PORT")=="9090") {
                        Console.Error.WriteLine("Bind for 0.0.0.0:9090 failed: port is already allocated");
                        return 1;
                    }
                    if (Environment.GetEnvironmentVariable("QD_ADMIN_PORT")!="19090" ||
                        Environment.GetEnvironmentVariable("QD_CHECK_PORT")!="19080") return 3;
                    File.WriteAllText("running.test","started");
                }
                else return 1;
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
$output = cmd.exe /d /c 'website\qingdun-docker.cmd <nul 2>&1'
if ($LASTEXITCODE -eq 0 -or "$output" -notmatch 'QD_ADMIN_PORT=19090') {
    Write-Output $output
    throw 'Missing port conflict guidance'
}
if (Select-String -LiteralPath "$root\.env" -SimpleMatch 'QD_ADMIN_PORT=') { throw 'Failed settings saved' }
Add-Content -LiteralPath "$root\.env" -Value '# preserve'
$env:QD_ADMIN_PORT = '19090'
$env:QD_CHECK_PORT = '19080'
foreach ($attempt in 1,2) {
    $output = cmd.exe /d /c 'website\qingdun-docker.cmd <nul'
    if ($LASTEXITCODE -ne 0 -or "$output" -notmatch 'TEST-CONSOLE-OK') {
        Write-Output $output
        throw 'Windows launcher failed'
    }
    Remove-Item Env:QD_ADMIN_PORT,Env:QD_CHECK_PORT -ErrorAction SilentlyContinue
}
if (-not (Select-String -LiteralPath "$root\.env" -SimpleMatch 'QD_ADMIN_PORT=19090')) { throw 'Admin port not saved' }
if (-not (Select-String -LiteralPath "$root\.env" -SimpleMatch 'QD_CHECK_PORT=19080')) { throw 'Check port not saved' }
if (-not (Select-String -LiteralPath "$root\.env" -SimpleMatch '# preserve')) { throw 'Settings lost' }
Copy-Item "$bin\docker.exe" "$bin\docker-compose.exe"
$env:NO_PLUGIN = '1'
$env:STANDALONE_VERSION = '1.29.2'
$output = cmd.exe /d /c 'website\qingdun-docker.cmd <nul 2>&1'
if ($LASTEXITCODE -eq 0 -or "$output" -notmatch 'Compose v2') { throw 'Expected rejection of Compose v1' }
$env:STANDALONE_VERSION = '2.27.1'
Remove-Item "$root\running.test"
$output = cmd.exe /d /c 'website\qingdun-docker.cmd <nul 2>&1'
if ($LASTEXITCODE -ne 0 -or "$output" -notmatch 'TEST-CONSOLE-OK' -or !(Test-Path "$root\running.test")) {
    Write-Output $output
    throw 'Standalone Windows Compose failed'
}
