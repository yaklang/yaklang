#!/usr/bin/env bash
# One command, fixed core target and scan flags, no inherited runtime tuning.
# Usage: bash scripts/ssa-scan-acceptance/run.sh --run-dir /mnt/data/scan-outputs/perf-core-yaklang/<unique-name>
set -euo pipefail
WT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$WT/scripts/ssa-scan-acceptance"
ROOT=/mnt/data/scan-outputs/perf-core-yaklang
TARGET=/home/wlz/Target/javacms/core
RUN="$ROOT/accept-$(date +%Y%m%d-%H%M%S)"
# Two full-core runs of the final binary. The gate compares against their
# union: one run alone cannot separate the documented dataflow drift from a
# regression.
BASELINES=(
  "$ROOT/perf-20261118/p6-revert-reset/debug/report.sarif"
  "$ROOT/perf-20261118/p6b-revert-reset/debug/report.sarif"
)
BASELINE_SET=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --run-dir) RUN="${2:?missing run directory}"; shift 2 ;;
    --baseline-report)
      if [[ "$BASELINE_SET" -eq 0 ]]; then BASELINES=(); BASELINE_SET=1; fi
      BASELINES+=("${2:?missing baseline report}"); shift 2 ;;
    *) printf 'unknown argument: %s\n' "$1" >&2; exit 2 ;;
  esac
done
for key in GOMEMLIMIT GOGC GOMAXPROCS GODEBUG GOFLAGS GOWORK; do
  [[ ! -v "$key" ]] || { printf 'refusing inherited runtime/build tuning: %s\n' "$key" >&2; exit 2; }
done
if env | grep -q '^YAK_SSA_'; then
  echo 'refusing inherited YAK_SSA_* tuning' >&2
  exit 2
fi
export GOCACHE=/mnt/data/cache/go-build
export GOMODCACHE=/mnt/data/cache/go-mod
export GOTMPDIR=/mnt/data/cache/go-tmp
export TMPDIR="$GOTMPDIR"
export PYTHONDONTWRITEBYTECODE=1
mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR" "$ROOT"
RUN="$(realpath -m "$RUN")"
case "$RUN" in "$ROOT"/*) ;; *) echo "output must be under $ROOT" >&2; exit 2 ;; esac
[[ -d "$TARGET" ]] || { echo 'core target missing' >&2; exit 2; }
[[ ${#BASELINES[@]} -ge 2 ]] || { echo 'at least two baseline reports are required' >&2; exit 2; }
for baseline in "${BASELINES[@]}"; do
  [[ -f "$baseline" ]] || { echo "baseline report missing: $baseline" >&2; exit 2; }
done
exec 9>"$ROOT/.core-bench.lock"
flock -n 9 || { echo 'another acceptance benchmark owns the machine lease' >&2; exit 2; }

# This host is shared with other agent sessions whose builds and corpus runs
# keep several cores busy for minutes. A timed run started under that load
# reports their CPU as our wall clock, so wait for the machine to go quiet
# before doing anything. The wait is bounded: past the bound, stop instead of
# producing a number that cannot be compared.
wait_for_quiet_machine() {
  local quiet=0 load1
  for _ in $(seq 1 120); do
    read -r load1 _ < /proc/loadavg || return 1
    if awk -v value="$load1" 'BEGIN { exit !(value <= 1.5) }'; then
      quiet=$((quiet + 1))
    else
      quiet=0
    fi
    [[ $quiet -ge 2 ]] && return 0
    sleep 10
  done
  return 1
}
wait_for_quiet_machine || {
  printf 'machine stayed busy (load1>1.5); not starting a timed run\n' >&2
  exit 2
}
python3 - <<'PY'
from pathlib import Path
import os
for entry in Path('/proc').iterdir():
    if not entry.name.isdigit():
        continue
    try:
        args=(entry/'cmdline').read_bytes().split(b'\0')
        exe=(entry/'exe').resolve().name
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        continue
    if exe.startswith('yak') and (b'code-scan' in args or b'ssa-compile' in args):
        raise SystemExit(f'refusing concurrent yak scan: pid={entry.name} executable={exe}')
for key in ('GOCACHE','GOMODCACHE','GOTMPDIR','TMPDIR'):
    path=Path(os.environ[key]).resolve()
    if not path.is_relative_to('/mnt/data') or not os.access(path,os.W_OK):
        raise SystemExit(f'invalid/unwritable {key}: {path}')
load1 = os.getloadavg()[0]
if load1 > 4.0:
    raise SystemExit(f'refusing contended benchmark: start 1-minute load={load1:.2f} limit=4.00')
PY
mkdir "$RUN" # Never reuse a run, database, report or profile directory.
mkdir "$RUN/debug" "$RUN/yakit-home"
export YAKIT_HOME="$RUN/yakit-home"
cd "$WT"
git rev-parse HEAD > "$RUN/commit.txt"
git status --porcelain=v1 > "$RUN/status.txt"
git diff --binary HEAD > "$RUN/source.patch"
go version > "$RUN/go-version.txt"
python3 - "$RUN" <<'PY'
from pathlib import Path
from datetime import datetime
import hashlib,json,os,subprocess,sys
run=Path(sys.argv[1])
files=subprocess.check_output(['git','ls-files','--others','--exclude-standard','-z']).split(b'\0')
untracked={}
for raw in files:
    if not raw: continue
    path=Path(os.fsdecode(raw))
    if path.is_file() and path.suffix in ('.go','.py','.sh','.md'):
        data=path.read_bytes()
        untracked[str(path)]={'sha256':hashlib.sha256(data).hexdigest(),'bytes':len(data)}
        dst=run/'source-untracked'/path
        dst.parent.mkdir(parents=True,exist_ok=True)
        dst.write_bytes(data)
record={'time':datetime.now().astimezone().isoformat(),'cwd':os.getcwd(),
        'environment':{k:os.environ.get(k) for k in ('GOCACHE','GOMODCACHE','GOTMPDIR','TMPDIR','YAKIT_HOME')},
        'target':'/home/wlz/Target/javacms/core','language':'java','untracked_source':untracked,
        'page_cache':'not dropped; cold application and SSA directories',
        'acceptance':{'baseline_mode':'union','missing_occurrences':0,'max_wall_seconds':660,'max_peak_rss_kib':14*2**20,'review_rules':112,'legacy_review_counter_floor':173735}}
(run/'preflight.json').write_text(json.dumps(record,indent=2)+'\n')
PY
python3 "$TOOL/measure.py" --label build --log "$RUN/build.log" --json "$RUN/build.json" -- \
  go build -p 8 -o "$RUN/yak" ./common/yak/cmd/yak.go
sha256sum "$RUN/yak" > "$RUN/binary.sha256"
go version -m "$RUN/yak" > "$RUN/binary-buildinfo.txt"
git diff --binary HEAD > "$RUN/source-after-build.patch"
cmp "$RUN/source.patch" "$RUN/source-after-build.patch"
# Wall time only means something on an idle machine: a full-core run keeps
# ~10 cores busy, so a competing build or scan stretches the wall clock while
# the CPU work stays flat. Record the load before and after so the acceptance
# report can say which kind of number it is.
#
# The acceptance build above saturates 8 cores, so the 1-minute average is still
# well over the 4.0 limit when it returns. Sampling immediately would fail an
# idle machine because of our own build, so wait again before recording.
wait_for_quiet_machine || {
  printf 'machine stayed busy after the build (load1>1.5); not starting the timed run\n' >&2
  exit 2
}
quiet=2
{ printf 'start %s %s\n' "$(date -Iseconds)" "$(cut -d' ' -f1-3 /proc/loadavg)"; } > "$RUN/loadavg.txt"
# The start sample is one instant; a competing build that begins later still
# stretches the wall clock. Keep sampling while the scan runs so the report can
# prove the machine stayed free.
{
  while :; do
    printf '%s %s\n' "$(date +%s)" "$(cut -d' ' -f1 /proc/loadavg)"
    sleep 15
  done
} > "$RUN/loadavg-samples.txt" &
load_sampler=$!
set +e
python3 "$TOOL/measure.py" --label core --log "$RUN/scan.log" --json "$RUN/measure.json" -- \
  "$RUN/yak" code-scan --target "$TARGET" --language java --database "$RUN/ssadb.db" \
  --no-save-risk --debug "$RUN/debug"
scan_rc=$?
kill "$load_sampler" 2>/dev/null || true
wait "$load_sampler" 2>/dev/null || true
baseline_args=()
for baseline in "${BASELINES[@]}"; do baseline_args+=(--baseline-report "$baseline"); done
{ printf 'end %s %s\n' "$(date -Iseconds)" "$(cut -d' ' -f1-3 /proc/loadavg)"; } >> "$RUN/loadavg.txt"
python3 "$TOOL/check.py" --run "$RUN" "${baseline_args[@]}" --max-wall 660 | tee "$RUN/acceptance.txt"
check_rc=${PIPESTATUS[0]}
set -e
printf 'scan_exit=%s acceptance_exit=%s\n' "$scan_rc" "$check_rc"
if [[ "$scan_rc" -ne 0 ]]; then exit 1; fi
exit "$check_rc"
