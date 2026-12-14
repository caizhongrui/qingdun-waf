"""Release maintainer tool for an already built and reviewed Win32 pair.
No third-party executable or source is downloaded. Run on a Windows test host.
"""
import argparse
import hashlib
import os
from pathlib import Path
import struct
import subprocess
import tempfile

OUTPUT = Path(__file__).resolve().parents[1] / "internal/connect/win_njs"

def pe_info(data):
    offset = struct.unpack_from("<I", data, 60)[0]
    if data[:2] != b"MZ" or data[offset:offset + 4] != b"PE\0\0":
        raise ValueError("Invalid Windows executable")
    machine, flags, magic = struct.unpack_from("<H16xHH", data, offset + 4)
    if magic not in (0x10b, 0x20b):
        raise ValueError("Invalid optional header")
    export = struct.unpack_from("<II", data, offset + 24 + (96 if magic == 0x10b else 112))
    return machine, bool(flags & 0x2000), all(export)

def stage(exe, dll, notices):
    binary, module = exe.read_bytes(), dll.read_bytes()
    arch, is_dll, exports = pe_info(binary)
    if is_dll or not exports:
        raise ValueError("nginx.exe does not export the required Nginx API")
    if pe_info(module) != (arch, True, True) or len(module) > 16 << 20:
        raise ValueError("Incompatible DLL")
    if not all(feature in module for feature in (b"readRequestArrayBuffer",b"js_access")):
        raise ValueError("Request inspection APIs missing")
    if os.name != "nt":
        raise RuntimeError("The pair must pass nginx -t on Windows before packaging")
    license_text = notices.read_text(encoding="utf-8").strip()
    if not license_text:
        raise ValueError("Include module and dependency notices")
    with tempfile.TemporaryDirectory() as tmp:
        root=Path(tmp)
        (root/"logs").mkdir()
        (root/"temp").mkdir()
        (root/"module.dll").write_bytes(module)
        (root/"probe.js").write_bytes((OUTPUT.parents[2]/"packaging/nginx/qingdun.js").read_bytes())
        (root/"check.conf").write_text("""
load_module module.dll;
error_log stderr;
events {}
http {
  access_log off;
  js_import qingdun from probe.js;
  js_shared_dict_zone zone=qingdun_break:128k timeout=2s;
  server {listen 127.0.0.1:19090; location / {js_access qingdun.check;}}
}
""",encoding="ascii")
        subprocess.run([str(exe.resolve()),"-p",root.as_posix()+"/","-t","-c","check.conf"],
                       cwd=exe.resolve().parent,timeout=15,check=True)
    fingerprint=hashlib.sha256(binary).hexdigest()
    if list(OUTPUT.glob(fingerprint+".*.dll")):
        raise ValueError("A module is already staged for this exact executable")
    (OUTPUT/(fingerprint+".txt")).write_text(license_text+"\n",encoding="utf-8")
    (OUTPUT/(fingerprint+"."+hashlib.sha256(module).hexdigest()+".dll")).write_bytes(module)

if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for flag in ("nginx","dll","notices"):
        parser.add_argument("--"+flag,type=Path,required=True)
    args=parser.parse_args()
    stage(args.nginx,args.dll,args.notices)
