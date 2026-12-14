"""Refresh the offline NGINX module index when maintaining the release.
No network or verification tooling is required during the normal WAF build.
Use sqv, or pass --docker to use sqv in the pinned nginx image.
"""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from email.parser import Parser
import argparse, hashlib, re, subprocess, tempfile

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / 'internal/connect/njs_catalog.tsv'
IMAGE = 'nginx:1.30.8@sha256:755983e0e0e568e4c86297cc91485d7a6f9fb73e42d8a19cdba3eac9e8b8cfc9'
# https://nginx.org/en/linux_packages.html
SIGNERS = {'8540A6F18833A80E9C1653A42FD21310B49F6B46',
           '573BFD6B3D8FBC641079A6ABABF5BD827BD9BF62',
           '9E9BE90EACBCDE69FE9B204CBCDCD8A38D88A2B3'}
SUITES = {'debian': ('bookworm', 'trixie'), 'ubuntu': ('jammy', 'noble', 'resolute')}

def fetch(path):
    return subprocess.check_output(['curl', '--proto', '=https', '-fsS', '--retry', '3', '--retry-all-errors',
                                   '--max-time', '35', 'https://nginx.org/' + path])

def index(item):
    system, suite, channel = item
    prefix = 'packages/' + ('mainline/' if channel == 'mainline' else '') + system + '/dists/' + suite + '/'
    with tempfile.TemporaryDirectory() as d:
        root = Path(d).resolve()
        meta = fetch(prefix + 'Release')
        (root / 'Release').write_bytes(meta)
        (root / 'Release.gpg').write_bytes(fetch(prefix + 'Release.gpg'))
        (root / 'nginx.asc').write_bytes(keys)
        cmd = ['docker', 'run', '--rm', '--network', 'none', '-v', str(root)+':/check:ro',
               '-w', '/check', '--entrypoint', 'sqv', IMAGE] if args.docker else ['sqv']
        signers = subprocess.check_output(cmd + ['--keyring','nginx.asc','--signature-file','Release.gpg','Release'],
                                          cwd=root, text=True).splitlines()
        if not SIGNERS.intersection(signers):
            raise ValueError('Unrecognized signing key')
    release = Parser().parsestr(meta.decode())
    if release['Codename'] != suite or release['Origin'] != 'nginx':
        raise ValueError(prefix)
    checks = {path: (digest, int(size)) for digest,size,path in
              (s.split() for s in release['SHA256'].splitlines() if s.strip())}
    rows = {}
    for arch in ('amd64','arm64'):
        path = f'nginx/binary-{arch}/Packages'
        packages = fetch(prefix+path)
        if checks[path] != (hashlib.sha256(packages).hexdigest(),len(packages)):
            raise ValueError('Packages checksum mismatch')
        for raw in packages.decode().strip().split('\n\n'):
            if not raw.startswith('Package: nginx-module-njs\n'):
                continue
            record = Parser().parsestr(raw)
            version = record['Version']
            m = re.fullmatch(r'(\d+\.\d+\.\d+)\+(\d+\.\d+\.\d+)-(\d+)~'+suite,version)
            if not m:
                continue
            nginx, njs, revision = m.groups()
            rank = (*map(int,njs.split('.')),int(revision))
            if rank[:3] < (0,9,9) or 'nginx-r'+nginx not in record['Depends'].split(', '):
                continue
            if record['Filename'] != f'pool/nginx/n/nginx-module-njs/nginx-module-njs_{version}_{arch}.deb':
                raise ValueError(record['Filename'])
            key = (nginx, arch)
            if key not in rows or rows[key][0] < rank:
                rows[key] = (rank, '\t'.join([system,channel,arch,version,record['SHA256']]))
    if not rows:
        raise ValueError('No compatible packages for '+prefix)
    print(channel, suite, len(rows),flush=True)
    return [row for _,row in rows.values()]

if __name__ == '__main__':
    ap=argparse.ArgumentParser()
    ap.add_argument('--docker',action='store_true')
    args=ap.parse_args()
    keys=fetch('keys/nginx_signing.key')
    work=[(system, suite, channel) for system, suites in SUITES.items() for suite in suites
          for channel in ['stable','mainline']]
    with ThreadPoolExecutor(max_workers=3) as pool:
        rows=sorted(row for group in pool.map(index,work) for row in group)
    OUTPUT.write_text('\n'.join(rows)+'\n')
