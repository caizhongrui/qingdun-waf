"""Build the self-contained test archives. Run from a host with Go 1.26 and Python 3."""
import argparse
import hashlib
import json
import re
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"
VERSION = re.search(r'^const Version = "([^"]+)"', (ROOT / "internal/update/release.go").read_text(), re.M)[1]
DOCKER_NAME = f"qingdun-waf-{VERSION}-docker"
TARGETS = {"linux": "amd64", "windows": "amd64", "darwin": "arm64"}


def go(env, *args):
    return subprocess.check_output(["go", *args], cwd=ROOT, env=env, text=True).strip()


def licenses(env, folder):
    for name in ("LICENSE", "NOTICE"):
        shutil.copy2(ROOT / name, folder)
    path = folder / "THIRD_PARTY_NOTICES.txt"
    # The portable bundle shares this notice file across all four executables.
    packages = set()
    for platform, arch in [*TARGETS.items(), ("linux", "arm64")]:
        target = dict(env, GOOS=platform, GOARCH=arch)
        packages.update(go(target, "list", "-mod=readonly", "-deps", "-f",
                           "{{if .Module}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}",
                           "./cmd/waf").splitlines())
    with path.open("w", encoding="utf-8") as notes:
        runtime = Path(go(env, "env", "GOROOT")) / "LICENSE"
        notes.write(go(env, "version") + "\n" + runtime.read_text() + "\n")
        notes.write("Browser assets retain their upstream notices in the console HTML.\n")
        for module in sorted((ROOT/"internal/connect/win_njs").glob("*.dll")):
            notes.write("\nWindows njs "+module.stem+"\n")
            notes.write(module.with_name(module.name.split(".")[0]+".txt").read_text(encoding="utf-8"))
        for entry in sorted(packages):
            if not entry or entry.startswith("qingdun|"):
                continue
            mod, ver, location = entry.split("|")
            notes.write("\n\n" + mod + " " + ver + "\n")
            files = [f for f in Path(location).iterdir()
                     if f.name.upper().startswith(("LICENSE", "LICENCE", "COPYING", "NOTICE")) and f.is_file()]
            if not files:
                raise ValueError("Missing license of " + mod)
            for file in sorted(files):
                notes.write(file.read_text(encoding="utf-8", errors="replace") + "\n")
    return path


def compile_binary(platform, arch, folder):
    env = dict(os.environ, GOOS=platform, GOARCH=arch, CGO_ENABLED="0", GOWORK="off")
    folder.mkdir()
    exe = folder / ("waf.exe" if platform == "windows" else "waf")
    go(env, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
       "-ldflags=-s -w", "-o", str(exe), "./cmd/waf")
    return env, exe


def plugin_files(folder):
    shutil.copy2(ROOT / "docs/12-proxies.md", folder / "12-proxies.md")
    shutil.copy2(ROOT / "docs/11-nginx.md", folder / "11-nginx.md")


def build(platform, arch, folder):
    env, exe = compile_binary(platform, arch, folder)
    notice = licenses(env, folder)
    if platform == "darwin":
        # A local console may still be serving the previous executable. Never
        # truncate the inode of a running process when producing a new build.
        results = []
        with tempfile.TemporaryDirectory(dir=DIST) as staging:
            for src in (exe, notice, folder / "LICENSE", folder / "NOTICE", ROOT / "packaging/打开轻盾.command"):
                dest = DIST / src.name
                os.replace(shutil.copy2(src, staging), dest)
                results.append(dest)
        return results
    plugin_files(folder)
    shutil.copy2(ROOT / "docs/09-development.md", folder / "README.md")
    shutil.copy2(ROOT / "docs/10-docker.md", folder / "10-docker.md")
    for path in (ROOT / "packaging" / platform).iterdir():
        if path.suffix in (".sh", ".service", ".timer", ".ps1"):
            shutil.copy2(path, folder)
    name = f"qingdun-waf-{VERSION}-{platform}-{arch}"
    if platform == "windows":
        archive = PLATFORMS / (name + ".zip")
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
            for file in sorted(folder.rglob("*")):
                z.write(file, name + "/" + file.relative_to(folder).as_posix())
    else:
        archive = PLATFORMS / (name + ".tar.gz")
        with tarfile.open(archive, "w:gz", compresslevel=6) as tar:
            for file in sorted(folder.rglob("*")):
                info = tar.gettarinfo(str(file), arcname=name + "/" + file.relative_to(folder).as_posix())
                info.uid = info.gid = 0
                info.uname = info.gname = "root"
                if file.is_dir():
                    tar.addfile(info)
                else:
                    with file.open("rb") as fp:
                        tar.addfile(info, fp)
    return [archive]


def docker_bundle(staging):
    """Ship both Linux architectures and a scratch-only Dockerfile for offline use."""
    name = DOCKER_NAME
    folder = staging / name
    artifacts = folder / "artifacts"
    (artifacts / "data" / "qingdun").mkdir(mode=0o700, parents=True)
    for file in ("LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.txt"):
        shutil.copy2(staging / "linux" / file, folder)
    (artifacts / "amd64").mkdir()
    shutil.copy2(staging / "linux" / "waf", artifacts / "amd64")
    compile_binary("linux", "arm64", artifacts / "arm64")
    subprocess.run(["docker", "build", "--target", "certificates",
                    "--output", "type=local,dest=" + str(artifacts), "."],
                   cwd=ROOT, check=True)
    dockerfile = (ROOT / "Dockerfile").read_text()
    stage = dockerfile.split("FROM scratch AS offline\n", 1)[1].split("FROM $", 1)[0]
    runtime = dockerfile.rsplit("FROM scratch\n", 1)[1]
    (folder / "Dockerfile").write_text(
        "FROM scratch AS package\n" + stage + "FROM scratch\n" + runtime)
    (folder / ".dockerignore").write_text("**\n!artifacts/\n!artifacts/**\n")
    compose = (ROOT / "compose.yaml").read_text()
    if "QD_IMAGE:-qingdun-waf:" + VERSION[1:] + "}" not in compose:
        raise ValueError("Update the default Compose image tag to match " + VERSION)
    compose = compose[:compose.index("    build:")] + "    build: .\n" + compose[compose.index("    pull_policy:"):]
    (folder / "compose.yaml").write_text(compose)
    plugin_files(folder)
    shutil.copy2(ROOT / "compose.nginx.yaml", folder)
    shutil.copy2(ROOT / "docs/10-docker.md", folder / "README.md")
    archive = PLATFORMS / (name + ".tar.gz")
    with tarfile.open(archive, "w:gz", compresslevel=6) as tar:
        for file in sorted(folder.rglob("*")):
            info = tar.gettarinfo(str(file), arcname=str(file.relative_to(staging)))
            info.uid = info.gid = 0
            info.uname = info.gname = "root"
            if file.is_dir():
                tar.addfile(info)
            else:
                with file.open("rb") as fp:
                    tar.addfile(info, fp)
    return archive


def portable(staging):
    """One offline download. Native Linux and Docker share the same Go binaries."""
    src = staging / DOCKER_NAME
    archive = DIST / "qingdun-waf.zip"
    with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
        for item in sorted((src / "artifacts").rglob("*")):
            z.write(item, "qingdun/" + item.relative_to(src).as_posix())
        for name in ["Dockerfile", ".dockerignore", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.txt", "11-nginx.md", "12-proxies.md"]:
            z.write(src / name, "qingdun/" + name)
        z.write(staging / "windows" / "waf.exe", "qingdun/waf.exe")
        z.write(staging / "darwin" / "waf", "qingdun/artifacts/macos/waf")
        z.write(ROOT / "packaging/portable/waf", "qingdun/waf")
        z.write(ROOT / "packaging/打开轻盾.command", "qingdun/打开轻盾.command")
        z.writestr("qingdun/启动轻盾.cmd", (ROOT / "packaging/portable/start.cmd").read_text().replace("\n","\r\n"))
        z.writestr("qingdun/启动 Docker 轻盾.cmd", '@echo off\r\ncd /d "%~dp0"\r\nwaf.exe docker-console\r\npause\r\n')
        for ext in ("command","sh"):
            z.write(ROOT / "packaging/portable/docker-console.sh", "qingdun/启动 Docker 轻盾."+ext)
        readme = (ROOT / "packaging/portable/README.md").read_text(encoding="utf-8")
        readme = readme.replace("](../../docs/", "](").replace("](../../LICENSE)", "](LICENSE)")
        z.writestr("qingdun/README.md", readme.replace("](../../NOTICE)", "](THIRD_PARTY_NOTICES.txt)"))
        # Preserve the customer's HTTPS port without requiring a second Compose file.
        compose = (src / "compose.yaml").read_text()
        settings = (src / "compose.nginx.yaml").read_text().split("!override", 1)[1]
        compose = compose[:compose.index("    ports:")] + "    ports:" + settings + compose[compose.index("    expose:"):]
        z.writestr("qingdun/compose.yaml", compose)
    return archive


def release_files(archive):
    """Stage the trusted feed and launchers without modifying the published site."""
    out = DIST / "website"
    out.mkdir(exist_ok=True)
    previous = json.loads((ROOT / "website/updates.json").read_text())
    size = archive.stat().st_size
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    def schema(db):
        return len(list((ROOT / "internal/storage/sqlite/migrations" / db).glob("*.sql")))
    info = dict(version=VERSION, size=size, sha256=digest,
                configSchema=schema("config"), eventSchema=schema("events"))
    (out / "updates.json").write_text(json.dumps(info, indent=2) + "\n")
    for name in ("docker.sh", "qingdun-docker.cmd"):
        source = (ROOT / "website" / name).read_text(encoding="utf-8")
        for old, new in ((previous["version"][1:], VERSION[1:]),
                         (previous["sha256"], digest), (str(previous["size"]), str(size)),
                         (f'{previous["size"]/1048576:.1f} MiB', f'{size/1048576:.1f} MiB')):
            if old not in source:
                raise ValueError(f"Out of sync with published manifest: {name} {old}")
            source = source.replace(old, new)
        (out / name).write_bytes((source.replace("\n", "\r\n") if name.endswith(".cmd") else source).encode())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--docker", action="store_true", help="also package the offline Docker Compose deployment")
    parser.add_argument("--output", type=Path, default=DIST, help="staging directory for local testing")
    args = parser.parse_args()
    DIST = args.output.resolve()
    PLATFORMS = DIST / "platforms"
    PLATFORMS.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        outputs = []
        for platform, arch in TARGETS.items():
            print("Building", platform, arch, flush=True)
            outputs.extend(build(platform, arch, Path(tmp) / platform))
        if args.docker:
            outputs.append(docker_bundle(Path(tmp)))
            outputs.append(portable(Path(tmp)))
            release_files(outputs[-1])
        with (DIST / "SHA256SUMS").open("w", encoding="utf-8") as sums:
            for file in outputs:
                sums.write(hashlib.sha256(file.read_bytes()).hexdigest() + "  " + file.relative_to(DIST).as_posix() + "\n")
