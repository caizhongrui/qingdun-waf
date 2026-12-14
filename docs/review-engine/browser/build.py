"""Rebuild the browser-only test worker. Takes three pinned, local CRS minimal ZIPs."""
import argparse
import base64
import gzip
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
from zipfile import ZipFile

HERE = Path(__file__).resolve().parent
INDEX = HERE.parents[2] / 'prototype/index.html'
PINS = {
    '4.25.2': 'bc804591ce5b6c8326235fe763ac09abefb99d5565e42f7a89c17e88ee582535',
    '4.30.0': '27ae3ce7a785472c42426270798ff1415cfd5dd5b8d4cea7fc2bebeed9334418',
    '4.31.0': '50c26eb612ddd914eb208799f2fc347a4129e833ad2424c520a6b76e8a91c9bf',
}


def bundle(folder, source):
    env = dict(os.environ, GOOS='js', GOARCH='wasm', CGO_ENABLED='0', GOWORK='off')

    def go(*args):
        return subprocess.check_output(['go', *args], cwd=folder, env=env, text=True).strip()

    for file in ['go.mod', 'go.sum']:
        shutil.copyfile(HERE.parent / file, folder / file)
    shutil.copyfile(HERE / 'main.go', folder / 'main.go')
    (folder / 'releases').mkdir()
    for ver, digest in PINS.items():
        name = f'coreruleset-{ver}-minimal.zip'
        data = (source / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError('Unexpected release digest for ' + name)
        (folder / 'releases' / name).write_bytes(data)
    go('build', '-mod=readonly', '-trimpath', '-tags', 'no_fs_access', '-ldflags=-s -w',
       '-o', 'test.wasm', '.')
    go('mod', 'verify')
    goroot = Path(go('env', 'GOROOT'))
    notices = ['Go standard library and WebAssembly runner\n' +
               (goroot / 'LICENSE').read_text(encoding='utf-8')]
    refs = go('list', '-deps', '-mod=readonly', '-f',
              '{{with .Module}}{{if not .Main}}{{.Path}}${{.Version}}|{{.Dir}}{{end}}{{end}}', '.')
    for line in sorted(set(refs.splitlines())):
        if line:
            name, path = line.split('|', 1)
            notices.append(name + '\n' + (Path(path) / 'LICENSE').read_text(encoding='utf-8'))
    with ZipFile(folder / 'releases/coreruleset-4.25.2-minimal.zip') as archive:
        notices.append('OWASP CRS ' + ' / '.join(PINS) + '\n' +
                       archive.read('coreruleset-4.25.2/LICENSE').decode())
    payload = gzip.compress((folder / 'test.wasm').read_bytes(), compresslevel=7, mtime=0)
    return {
        'goRunner': (goroot / 'lib/wasm/wasm_exec.js').read_text(encoding='utf-8'),
        'engineNotices': '\n\n'.join(notices),
        'reviewModule': base64.b64encode(payload).decode('ascii'),
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('archives', type=Path, help='local directory containing the three ZIP files')
    parser.add_argument('--output', type=Path, default=INDEX)
    args = parser.parse_args()
    html = INDEX.read_text(encoding='utf-8')
    with TemporaryDirectory() as tmp:
        for key, content in bundle(Path(tmp), args.archives).items():
            tag = f'id="{key}">'
            if html.count(tag) != 1 or '</script' in content.lower():
                raise ValueError('Invalid embedded asset ' + key)
            start = html.index(tag) + len(tag)
            end = html.index('</script>', start)
            html = html[:start] + content + html[end:]
    args.output.write_text(html, encoding='utf-8')
