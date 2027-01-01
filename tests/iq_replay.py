"""Reproduce the 96.9 MHz reference regression (Windows, Python 3.11+).
Pass the original IQ WAV or --cached to reuse the extracted channels and ADC fixture.
Requires numpy, scipy, C++20, Verilator, Go. Does not connect to a receiver.
"""
from pathlib import Path
import argparse
import os
import json
import shutil
import subprocess
import sys

root = Path(__file__).resolve().parents[1]
out = root / 'work' / 'iq96'
pdf = root / 'output' / 'pdf'
parser = argparse.ArgumentParser(description=__doc__)
source = parser.add_mutually_exclusive_group(required=True)
source.add_argument('--wav', type=Path)
source.add_argument('--cached', action='store_true')
args = parser.parse_args()
out.mkdir(parents=True, exist_ok=True)
pdf.mkdir(parents=True, exist_ok=True)

def run(*cmd):
    subprocess.run([str(x) for x in cmd], cwd=out, check=True)

def script(name, *params):
    run(sys.executable, '-B', root / 'tests' / name, *params)

for mem in (root / 'rtl').glob('*.mem'):
    shutil.copyfile(mem, out / mem.name)
if args.wav:
    wav = args.wav.resolve(strict=True)
    if not wav.name.startswith('baseband_97898986Hz_') or wav.stat().st_size != 7732000044:
        raise ValueError('This regression requires the original 96.9 MHz IQ16 recording')
    script('iq_extract.py', wav, out, 96900000, 96100000, 107100000, 96700000)
    script('iq_check.py', out)
    run('g++','-std=c++20','-O3','-march=native','-static','-o','ddc.exe',root/'tests/iq_ddc.cpp')
    script('iq_resample.py', wav, out, 96900000)

meta = json.loads((out/'source.json').read_text())
run('g++','-std=c++20','-O3','-march=native','-static','-o','mpx.exe',root/'tests/iq_mpx.cpp')
script('compile.py','iq_rtl','iq_rtl.cpp','iq_rtl.v')
run(out/'iq_rtl.exe', 96900000-meta['center'])
run(out/'mpx.exe', '96900000.cic', '96900000.mpx')
# Verilator stops on the last input clock. Compare only valid, flushed output words.
for stage, target, n, size in [('cic','96900000.cic',122879,8),('fir','compare.fir',40959,8),
                                ('mpx','96900000.mpx',40959,4)]:
    got = (out/('check.'+stage)).read_bytes()
    with (out/target).open('rb') as f:
        if len(got) != size*n or got != f.read(size*n):
            raise ValueError('Verilator mismatch: '+stage)
    print(f'{stage} verified: {n} exact matches', flush=True)
os.environ.update(IQ_DIR=str(out), IQ_PDF=str(pdf/'YLESUOMI_96.9'))
run('go','test','-C',root/'sw','-run','^TestIQReplay$','-count=1','-v','.')

