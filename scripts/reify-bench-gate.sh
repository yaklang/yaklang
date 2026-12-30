#!/usr/bin/env bash
# One-command gate for reify optimization work. Runs sequentially and keeps all
# outputs under /mnt/data/scan-outputs/<run-id>. Never set worker flags.
set -euo pipefail

MODE="${1:-test}"
RUN_ID="${2:-reify-gate-$(date +%Y%m%d-%H%M%S)}"
RUN="/mnt/data/scan-outputs/${RUN_ID}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

export GOCACHE="${GOCACHE:-/mnt/work/cache/go-build}"
export GOMODCACHE="${GOMODCACHE:-/mnt/work/cache/go-mod}"
export GOTMPDIR="${GOTMPDIR:-/mnt/work/cache/go-tmp}"
export TMPDIR="${TMPDIR:-$GOTMPDIR}"
export YAKIT_HOME="$RUN/yakit-home"

case "$GOCACHE" in /mnt/work/*) ;; *) echo "GOCACHE must be under /mnt/work: $GOCACHE" >&2; exit 2;; esac
case "$GOMODCACHE" in /mnt/work/*) ;; *) echo "GOMODCACHE must be under /mnt/work: $GOMODCACHE" >&2; exit 2;; esac
case "$GOTMPDIR" in /mnt/work/*) ;; *) echo "GOTMPDIR must be under /mnt/work: $GOTMPDIR" >&2; exit 2;; esac
mkdir -p "$RUN/yakit-home" "$RUN/logs" "$RUN/bin" "$GOTMPDIR"
if [ ! -w "$GOCACHE" ] || [ ! -w "$GOMODCACHE" ] || [ ! -w "$GOTMPDIR" ] || [ ! -w "$RUN" ]; then
  echo "cache or output directory is not writable" >&2
  exit 2
fi
echo "GOCACHE=$GOCACHE GOMODCACHE=$GOMODCACHE TMPDIR=$TMPDIR YAKIT_HOME=$YAKIT_HOME RUN=$RUN"

cd "$ROOT"
export GOCACHE GOMODCACHE GOTMPDIR TMPDIR YAKIT_HOME

if [ "$MODE" = "test" ] || [ "$MODE" = "all" ]; then
  scripts/ssa-test.sh -count=1 -timeout 300s ./common/yak/reify/... > "$RUN/logs/test-reify-all.log" 2>&1
  tail -n 5 "$RUN/logs/test-reify-all.log"
fi

if [ "$MODE" = "test" ] || [ "$MODE" = "corpus" ] || [ "$MODE" = "all" ]; then
  go build -o "$RUN/bin/reify" ./common/yak/reify/cmd/reify
fi

if [ "$MODE" = "corpus" ] || [ "$MODE" = "all" ]; then
  CORPUS_ROOT="${REIFY_CORPUS_ROOT:-/mnt/data/scan-outputs/reify-compare-20261224-1500}"
  JOBS="$RUN/jobs-all.tsv"
  if [ -f "$CORPUS_ROOT/samples/jobs-all.tsv" ]; then
    cp "$CORPUS_ROOT/samples/jobs-all.tsv" "$JOBS"
  else
    MANIFEST="${REIFY_MANIFEST:-/mnt/work/binary/MANIFEST.tsv}"
    if [ ! -f "$MANIFEST" ]; then
      echo "corpus jobs file and manifest missing: $JOBS / $MANIFEST" >&2
      exit 2
    fi
    python3 - "$MANIFEST" "$JOBS" <<'PY'
import csv, sys
manifest, out = sys.argv[1], sys.argv[2]
special = {
    'app-bundles/Chrome': '/mnt/work/binary/app-bundles/Google_Chrome_Google Chrome',
    'app-bundles/Code': '/mnt/work/binary/app-bundles/Visual_Studio_Code_Code',
    'app-bundles/idea': '/mnt/work/binary/app-bundles/IntelliJ_IDEA_idea',
}
rows = []
with open(manifest, newline='') as f:
    for r in csv.DictReader(f, delimiter='\t'):
        key = r['dir'] + '/' + r['file']
        if key == 'pe-packed/ACOdyssey.exe':
            continue
        path = special.get(key, '/mnt/work/binary/' + key)
        stem = key.replace('/', '__')
        rows.append((key, path, stem))
if len(rows) != 100:
    raise SystemExit(f'expected 100 corpus jobs, got {len(rows)}')
with open(out, 'w') as f:
    for key, path, stem in rows:
        f.write(f'{key}\t{path}\t{stem}\n')
PY
  fi
  OUT="$RUN/corpus-out"
  mkdir -p "$OUT"
  python3 - "$RUN/bin/reify" "$JOBS" "$OUT" "$RUN" <<'PY'
import json, os, signal, subprocess, sys, time
from pathlib import Path
exe, jobs_path, out, run = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]), Path(sys.argv[4])
jobs = [l.split('\t') for l in jobs_path.read_text().splitlines() if l.strip()]
env = dict(os.environ, YAKIT_HOME=str(run / 'yakit-home'))
rows = []
start_all = time.monotonic()
with (out / 'results.jsonl').open('w') as jf:
    for i, (key, path, stem) in enumerate(jobs, 1):
        cpath, epath = out / (stem + '.c'), out / (stem + '.err')
        start = time.monotonic()
        timed_out = False
        with cpath.open('wb') as fo, epath.open('wb') as fe:
            proc = subprocess.Popen([exe, 'lift', '--mode', 'source', '--raw', path],
                                    stdout=fo, stderr=fe, env=env, start_new_session=True)
            while True:
                wpid, st, ru = os.wait4(proc.pid, os.WNOHANG)
                if wpid == proc.pid:
                    break
                if time.monotonic() - start > 300:
                    timed_out = True
                    try: os.killpg(proc.pid, signal.SIGKILL)
                    except ProcessLookupError: pass
                    wpid, st, ru = os.wait4(proc.pid, 0)
                    break
                time.sleep(0.05)
            rc = os.waitstatus_to_exitcode(st)
        wall = time.monotonic() - start
        row = {'key': key, 'stem': stem, 'path': path, 'seconds': round(wall, 4),
               'rss_mib': round(ru.ru_maxrss / 1024.0, 2), 'code': rc,
               'timed_out': timed_out, 'bytes': cpath.stat().st_size,
               'lines': cpath.read_bytes().count(b'\n')}
        rows.append(row); jf.write(json.dumps(row) + '\n'); jf.flush()
        if i % 10 == 0 or rc != 0:
            print(f"[{i}/{len(jobs)}] {key} rc={rc} timeout={timed_out} t={wall:.2f}s", flush=True)
summary = {'jobs': len(rows), 'seconds': round(time.monotonic() - start_all, 2),
           'ok': sum(r['code'] == 0 and not r['timed_out'] for r in rows),
           'failed': sum(r['code'] != 0 and not r['timed_out'] for r in rows),
           'timeouts': sum(r['timed_out'] for r in rows),
           'max_rss_mib': max((r['rss_mib'] for r in rows), default=0)}
(out / 'SUMMARY.json').write_text(json.dumps(summary, indent=1) + '\n')
print('SUMMARY', summary, flush=True)
PY
  # Strict clang syntax gate, parallel over the generated C files.
  mkdir -p "$RUN/clang-strict"
  python3 - "$OUT" "$RUN/clang-strict" "$RUN/clang-summary.json" <<'PY'
import json, os, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
out, logdir, summary_path = Path(sys.argv[1]), Path(sys.argv[2]), Path(sys.argv[3])
files = sorted(out.glob('*.c'))
flags = ['clang', '-std=c11', '-D_GNU_SOURCE', '-fsyntax-only',
         '-Wno-deprecated-non-prototype', '-Werror=implicit-function-declaration',
         '-Werror=implicit-int', '-Werror=int-conversion',
         '-Werror=incompatible-pointer-types']
def run(path):
    lp = logdir / (path.name + '.log')
    with lp.open('wb') as lf:
        p = subprocess.run(flags + [str(path)], stdout=lf, stderr=subprocess.STDOUT)
    return path.name, lp, p.returncode
t0 = time.time()
bad = []
with ThreadPoolExecutor(max_workers=8) as ex:
    for name, lp, rc in ex.map(run, files):
        if rc != 0:
            bad.append((name, rc, str(lp)))
print(json.dumps({'files': len(files), 'ok': len(files) - len(bad), 'bad': bad,
                  'seconds': round(time.time() - t0, 2)}, indent=1), flush=True)
summary_path.write_text(json.dumps({'files': len(files), 'ok': len(files) - len(bad),
                                    'bad': [b[0] for b in bad],
                                    'seconds': round(time.time() - t0, 2)}, indent=1) + '\n')
PY
  # Code hygiene scorecard + clang warning classes.
  python3 - "$OUT" "$RUN/clang-strict" "$RUN/hygiene.json" "$RUN/GATE_REPORT.md" "$RUN" <<'PY'
import collections, json, re, sys
from pathlib import Path
out, clangdir, hyg_path, report_path, run = map(Path, sys.argv[1:6])
MACRO_RE = re.compile(r'\b__reify_[A-Za-z0-9_]*\s*\(')
ABI_HELPER_RE = re.compile(r'\breify_(?:ptr_to_|u64_to_)[A-Za-z0-9_]*\s*\(')
GOTO_FLAG_RE = re.compile(r'\b__reify_goto_flag\b')
DEREF_STORE_RE = re.compile(r'\*\s*\([^;=\n]*\)\s*=[^=]|\*\s*[A-Za-z_][A-Za-z0-9_]*\s*=[^=]')
V128_STORE_RE = re.compile(r'__reify_v128_t\s*\*\)\s*[^;=\n]*=\s*')
PACKED_FUNC_CLOSE_RE = re.compile(r'^[ \t]*return [^;\n]+;[ \t]*\}[ \t]*$', re.M)
NESTED_PTR_RE = re.compile(r'__reify_ptr\s*\(\s*__reify_ptr\s*\(')
EMPTY_RE = re.compile(r'\bif\s*\([^;{}]*\)\s*\{\s*\}\s*else\s*\{')
EMPTY_BOTH_RE = re.compile(r'\bif\s*\([^;{}]*\)\s*\{\s*\}\s*else\s*\{\s*\}')
GOTO_RE = re.compile(r'\bgoto\s+L_')
WARN_RE = re.compile(r'warning: .*?\[-W([^\]]+)\]')
ERROR_RE = re.compile(r'^[^:\n]+:\d+:\d+: error:', re.M)
TYPE_NAMES = r'(?:void|char|short|int|long|float|double|bool|_Bool|size_t|ssize_t|u?int(?:8|16|32|64|ptr)_t|intptr_t|ptrdiff_t|wchar_t|uint|u?int)'
CAST_RE = re.compile(r'\(\s*(?:(?:const|volatile|unsigned|signed|struct|union|enum)\s+)*' + TYPE_NAMES + r'(?:\s+(?:int|long|short|char|void|\*))*\s*(?:\*+\s*)?\)')
TOKEN_RE = re.compile(r'[A-Za-z0-9_$]+')
def allowed_overlong_line(line):
    s = line.strip()
    if not s:
        return True
    if s.startswith(('/*', '//', '*')):
        return True
    tokens = TOKEN_RE.findall(s)
    if not tokens:
        return False
    longest = max(len(t) for t in tokens)
    if len(s) == longest:
        return True
    if longest >= 80 and len(s) - longest <= 24:
        return True
    return False
def nested_uptr_casts(text):
    count = 0
    for m in re.finditer(r'\(uintptr_t\)', text):
        j = m.end()
        while j < len(text) and text[j] in ' \t\n':
            j += 1
        if j >= len(text):
            continue
        if text[j] == '(':
            depth = 0
            k = j
            while k < len(text):
                if text[k] == '(':
                    depth += 1
                elif text[k] == ')':
                    depth -= 1
                    if depth == 0:
                        break
                k += 1
            op = text[j:k + 1]
        else:
            k = j
            while k < len(text) and text[k] not in ';,)\n':
                k += 1
            op = text[j:k]
        if '(uintptr_t)' in op:
            count += 1
    return count
def break_dead_count(lines):
    n = 0
    for i, line in enumerate(lines):
        if line.strip() not in ('break;', 'continue;', 'return;'):
            continue
        indent = len(line) - len(line.lstrip())
        j = i + 1
        while j < len(lines):
            t = lines[j].strip()
            if not t:
                j += 1; continue
            ind = len(lines[j]) - len(lines[j].lstrip())
            if ind < indent:
                break
            if ind == indent and (t.startswith('}') or t.startswith('case ') or t.startswith('default:')):
                break
            if re.match(r'^[A-Za-z_][A-Za-z0-9_]*:\s*;?\s*$', t):
                break
            n += 1; j += 1
    return n
stats = collections.Counter()
for f in sorted(out.glob('*.c')):
    s = f.read_text(errors='replace')
    lines = s.splitlines()
    stats['files'] += 1
    stats['bytes'] += len(s.encode())
    stats['lines'] += len(lines)
    stats['total_lines'] += len(lines)
    stats['total_casts'] += len(CAST_RE.findall(s))
    stats['uintptr_t_casts'] += s.count('(uintptr_t)')
    stats['bslash_wrap'] += s.count('\\\n')
    stats['uptr_chains'] += nested_uptr_casts(s)
    for l in lines:
        n = len(l)
        allowed = n > 140 and allowed_overlong_line(l)
        if n > 140:
            stats['lines_gt_140_raw'] += 1
            if not allowed: stats['lines_gt_140'] += 1
        if n > 250:
            stats['lines_gt_250_raw'] += 1
            if not allowed: stats['lines_gt_250'] += 1
        if n > 500:
            stats['lines_gt_500_raw'] += 1
            if not allowed: stats['lines_gt_500'] += 1
    stats['macro_calls'] += len(MACRO_RE.findall(s))
    stats['abi_helper_calls'] += len(ABI_HELPER_RE.findall(s))
    stats['goto_flag_refs'] += len(GOTO_FLAG_RE.findall(s))
    stats['deref_stores'] += len(DEREF_STORE_RE.findall(s))
    stats['v128_stores'] += len(V128_STORE_RE.findall(s))
    stats['packed_func_close'] += len(PACKED_FUNC_CLOSE_RE.findall(s))
    stats['nested_ptr'] += len(NESTED_PTR_RE.findall(s))
    stats['empty_if_else'] += len(EMPTY_RE.findall(s))
    stats['empty_if_else_both'] += len(EMPTY_BOTH_RE.findall(s))
    stats['missing_arg'] += s.count('reify_missing_arg_')
    stats['stack_chk_fail'] += s.count('__stack_chk_fail')
    stats['mask32'] += s.count('& 0xffffffffULL')
    stats['break_dead'] += break_dead_count(lines)
    stats['goto_total'] += len(GOTO_RE.findall(s))
    if f.name.startswith('pe-x86__'):
        stats['pe_x86_mask32'] += s.count('& 0xffffffffULL')
warnings = collections.Counter()
clang_files = 0
clang_err_files = 0
for lp in sorted(clangdir.glob('*.log')):
    clang_files += 1
    s = lp.read_text(errors='replace')
    if ERROR_RE.search(s):
        clang_err_files += 1
    for m in WARN_RE.finditer(s):
        warnings[m.group(1)] += 1
hygiene = dict(stats)
clang = {'files': clang_files, 'error_files': clang_err_files,
         'warnings': sum(warnings.values()), 'by_kind': dict(warnings.most_common())}
data = {'corpus': hygiene, 'clang': clang}
hyg_path.write_text(json.dumps(data, indent=2) + '\n')
summary = {}
sp = out / 'SUMMARY.json'
if sp.exists():
    summary = json.loads(sp.read_text())
rows = []
rp = out / 'results.jsonl'
if rp.exists():
    rows = [json.loads(l) for l in rp.read_text().splitlines() if l.strip()]
slow = sorted(rows, key=lambda r: r.get('seconds', 0), reverse=True)[:5]
report = []
report.append(f'# Reify Benchmark Gate Report ({run.name})\n')
report.append('## Corpus\n')
report.append(f'- jobs: {summary.get("jobs", 0)}, ok: {summary.get("ok", 0)}, failed: {summary.get("failed", 0)}, timeouts: {summary.get("timeouts", 0)}')
report.append(f'- wall seconds: {summary.get("seconds", 0)}, max RSS MiB: {summary.get("max_rss_mib", 0)}')
report.append('- slowest: ' + ', '.join(f'{r["key"]}={r["seconds"]}s/{r["rss_mib"]}MiB' for r in slow))
report.append('\n## Clang strict\n')
report.append(f'- files: {clang["files"]}, error files: {clang["error_files"]}, warnings: {clang["warnings"]}')
for k, v in warnings.most_common(15):
    report.append(f'  - {k}: {v}')
report.append('\n## Code hygiene\n')
for k in ('bytes', 'lines', 'total_lines', 'total_casts', 'uintptr_t_casts', 'uptr_chains', 'bslash_wrap',
          'lines_gt_140_raw', 'lines_gt_140', 'lines_gt_250_raw', 'lines_gt_250', 'lines_gt_500_raw', 'lines_gt_500',
          'macro_calls', 'abi_helper_calls', 'goto_flag_refs', 'deref_stores', 'v128_stores', 'packed_func_close',
          'nested_ptr', 'empty_if_else', 'empty_if_else_both', 'missing_arg', 'stack_chk_fail',
          'mask32', 'pe_x86_mask32', 'break_dead', 'goto_total'):
    report.append(f'- {k}: {stats.get(k, 0)}')
report.append('\n## R-Z / R-G\n')
report.append('- status: unverified (ground-truth comparison artifacts are missing locally).')
report.append('- note: reproduce with the local Zword/Ghidra scoreboard once reference corpora are restored.')
checks = []
def check(name, ok, detail):
    checks.append({'name': name, 'ok': bool(ok), 'detail': detail})
check('corpus_ok', summary.get('ok', 0) == summary.get('jobs', 0) and summary.get('failed', 0) == 0,
      f'ok={summary.get("ok", 0)}/{summary.get("jobs", 0)} failed={summary.get("failed", 0)}')
check('corpus_timeouts', summary.get('timeouts', 0) == 0, f'timeouts={summary.get("timeouts", 0)}')
check('max_rss', summary.get('max_rss_mib', 0) <= 700.0, f'max_rss_mib={summary.get("max_rss_mib", 0)} (limit 700)')
check('clang_errors', clang['error_files'] == 0, f'error_files={clang["error_files"]}')
def hcheck(name, limit, detail):
    v = stats.get(name, 0)
    check(name, v == limit, detail + f' (actual={v}, limit={limit})')
def lcheck(name, limit, detail):
    v = stats.get(name, 0)
    check(name, v <= limit, detail + f' (actual={v}, limit={limit})')
def gcheck(name, limit, detail):
    v = stats.get(name, 0)
    check(name, v >= limit, detail + f' (actual={v}, limit={limit})')
hcheck('lines_gt_140', 0, 'no non-token lines > 140 chars')
hcheck('lines_gt_250', 0, 'no non-token lines > 250 chars')
hcheck('lines_gt_500', 0, 'no non-token lines > 500 chars')
lcheck('total_lines', 3300000, 'total source lines bounded (no multi-statement packing)')
lcheck('total_casts', 950000, 'total casts bounded')
lcheck('uintptr_t_casts', 250000, 'uintptr_t casts bounded')
gcheck('deref_stores', 240000, 'memory stores preserved')
gcheck('v128_stores', 40000, 'v128 stores preserved')
lcheck('abi_helper_calls', 50000, 'ABI helper calls bounded')
hcheck('packed_func_close', 0, 'no packed function closing braces')
hcheck('uptr_chains', 0, 'no nested uintptr_t chains')
hcheck('bslash_wrap', 0, 'no backslash line continuation')
hcheck('nested_ptr', 0, 'no nested __reify_ptr macros')
hcheck('empty_if_else', 0, 'no empty if/else')
hcheck('empty_if_else_both', 0, 'no empty if/else both')
hcheck('break_dead', 0, 'no dead statements after break/continue/return')
hcheck('mask32', 0, 'no 32-bit mask residue')
hcheck('pe_x86_mask32', 0, 'no PE x86 32-bit mask residue')
lcheck('missing_arg', 100, 'missing args bounded')
lcheck('stack_chk_fail', 1100, 'stack canary residue bounded')
lcheck('macro_calls', 120000, 'readable macro calls bounded')
check('clang_warnings', clang['warnings'] <= 20000, f'clang_warnings={clang["warnings"]} (limit 20000)')
failed = [c for c in checks if not c['ok']]
data['gate'] = {'status': 'pass' if not failed else 'fail', 'checks': checks}
hyg_path.write_text(json.dumps(data, indent=2) + '\n')
report.append('\n## Gate checks\n')
report.append(f'- verdict: {"PASS" if not failed else "FAIL"} ({len(checks) - len(failed)}/{len(checks)})')
for c in checks:
    report.append(f'- [{"pass" if c["ok"] else "FAIL"}] {c["name"]}: {c["detail"]}')
by_key = {r.get('key'): r for r in rows}
report.append('\n## Performance targets (informational)\n')
report.append(f'- corpus wall: {summary.get("seconds", 0)}s (target < 140s, {"met" if summary.get("seconds", 999) < 140 else "unmet"})')
for key, limit in (('elf-x86_64/opencode', 6.0), ('elf-x86_64/sunshine', 5.0)):
    r = by_key.get(key)
    if r:
        secs = r.get('seconds', 0)
        report.append(f'- {key}: {secs}s (target < {limit}s, {"met" if secs < limit else "unmet"})')
report_path.write_text('\n'.join(report) + '\n')
print(json.dumps(data, indent=2))
if failed:
    raise SystemExit(1)
PY
fi
