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
  JOBS="$CORPUS_ROOT/samples/jobs-all.tsv"
  OUT="$RUN/corpus-out"
  mkdir -p "$OUT"
  if [ -f "$JOBS" ]; then
    python3 - "$RUN/bin/reify" "$JOBS" "$OUT" "$RUN" <<'PY'
import json, os, signal, statistics, subprocess, sys, time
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
  else
    echo "corpus jobs file missing: $JOBS" >&2
    exit 2
  fi
fi
