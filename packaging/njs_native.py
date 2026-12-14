"""Refresh exact filenames only. The installer verifies vendor signatures
with embedded public keys AND checks the signed package identity at runtime.
"""
import re
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import unquote
from njs_catalog import ROOT, fetch

def versions(item):
    family, suite, arch, channel = item
    rpm = family == 'centos'
    folder = f'{family}/{suite}/' + (f'{arch}/RPMS/' if rpm else f'main/{arch}/')
    html = unquote(fetch('packages/' + ('mainline/' if channel == 'mainline' else '') + folder).decode())
    suffix = (r'\+(\d+\.\d+\.\d+)-(\d+)\.el'+suite+r'\.ngx\.'+arch+r'\.rpm'
              if rpm else r'\.(\d+\.\d+\.\d+)-r(\d+)\.apk')
    rows = {}
    for core, js, rev in re.findall(r'href="nginx-module-njs-(1\.3[01]\.\d+)'+suffix+'"', html):
        rank = (*map(int,js.split('.')),int(rev))
        if rank[:3] >= (0,9,9) and rank > rows.get(core,((),''))[0]:
            version = core+'+'+js+'-'+rev
            rows[core] = rank, '\t'.join([family, suite, arch, channel, version])
    if not rows:
        raise ValueError(item)
    print(folder,channel,len(rows),flush=True)
    return [row for _, row in rows.values()]

if __name__ == '__main__':
    jobs = [(family, suite, arch, channel)
            for family, suites in [('centos', ['8','9','10']),('alpine',['v3.22','v3.23','v3.24','v3.25'])]
            for suite in suites for arch in ['aarch64','x86_64'] for channel in ['stable','mainline']]
    with ThreadPoolExecutor(max_workers=4) as pool:
        rows = sorted(row for group in pool.map(versions,jobs) for row in group)
    (ROOT/'internal/connect/njs_native.tsv').write_text('\n'.join(rows)+'\n')
