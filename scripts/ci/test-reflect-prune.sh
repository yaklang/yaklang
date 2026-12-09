#!/usr/bin/env bash
set -euo pipefail

# Build yak with the reflect-prune linker and verify startup + reflection anchors.
# Pure Go/bash (no Python dependency) so developers can run the exact CI gate locally.
#
# Usage:
#   ./scripts/ci/test-reflect-prune.sh [--yak-out <path>] [--profile <on|off>]

YAK_OUT=""
PROFILE="on"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --yak-out)
      [[ $# -ge 2 ]] || { echo "missing value for --yak-out" >&2; exit 2; }
      YAK_OUT="$2"
      shift 2
      ;;
    --profile)
      [[ $# -ge 2 ]] || { echo "missing value for --profile" >&2; exit 2; }
      PROFILE="$2"
      shift 2
      ;;
    -h|--help)
      echo "usage: $0 [--yak-out <path>] [--profile <on|off>]"
      exit 0
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

BASE_TMP="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
WORK_DIR="$(mktemp -d "$BASE_TMP/yak-reflect-prune-ci.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

PRUNE_DIR="$WORK_DIR/prune"
ANCHOR_DIR="$WORK_DIR/anchor"
GATE_HOME="$WORK_DIR/gate-home"
mkdir -p "$PRUNE_DIR" "$ANCHOR_DIR" "$GATE_HOME"

if [[ -z "$YAK_OUT" ]]; then
  YAK_OUT="$WORK_DIR/yak"
else
  mkdir -p "$(dirname "$YAK_OUT")"
fi

echo "==> [1/6] Test reflect-prune-link against Go toolchain"
go test -v -count=1 ./tools/reflect-prune-link/...

echo "==> [2/6] Build yak binary (reflect-prune profile: $PROFILE)"
CGO_ENABLED=0 go build -buildvcs=false -o "$PRUNE_DIR/reflect-prune-link" ./tools/reflect-prune-link
"$PRUNE_DIR/reflect-prune-link" prepare -o "$PRUNE_DIR/yak-link"
go build \
  -toolexec="$PRUNE_DIR/reflect-prune-link exec --link $PRUNE_DIR/yak-link --profile $PROFILE --verbose --" \
  -o "$YAK_OUT" \
  common/yak/cmd/yak.go
ls -lh "$YAK_OUT"

echo "==> [3/6] Verify reflect-pruned yak fresh startup and reflection gate"
GATE_SCRIPT="$GATE_HOME/gate.yak"
cat > "$GATE_SCRIPT" <<'EOF'
assert str.ToUpper("yak") == "YAK"
vm = js.New()
v, err = vm.RunString("20 + 22")
die(err)
assert v.ToInteger() == 42
prog, err = ssa.Parse(`<?php $x = $_GET["a"]; echo $x;`, ssa.withLanguage("php"))
die(err)
res = prog.SyntaxFlow(`$_GET as $src; $src --> * as $sink;`)
assert res != nil && string(prog.GetLanguage()) == "php"
println("REFLECT_PRUNE_GATE_OK")
EOF

LOG_FILE="$WORK_DIR/yak-reflect-gate.log"
YAKIT_HOME="$GATE_HOME" "$YAK_OUT" "$GATE_SCRIPT" 2>&1 | tee "$LOG_FILE"
grep -q "REFLECT_PRUNE_GATE_OK" "$LOG_FILE"
if grep -Eq "initialize database failed|parse error with panic" "$LOG_FILE"; then
  echo "::error::Reflect-pruned yak binary hit DB init or yak2ssa reflection panic" >&2
  exit 1
fi

echo "==> [4/6] Record stock reflection golden (unpruned linker)"
YAK_REFLECT_GOLDEN_OUT="$ANCHOR_DIR/reflect-golden.ndjson" \
  go test -v -count=1 -run '^TestReflectPruneScriptClosureAnchor$' ./common/yak
test -s "$ANCHOR_DIR/reflect-golden.ndjson"
echo "stock reflection golden entries: $(wc -l < "$ANCHOR_DIR/reflect-golden.ndjson")"

echo "==> [5/6] Verify reflect-pruned closure, golden diff and native reflection anchors (--profile on)"
ANCHOR_PATTERN='^(TestReflectPruneScriptClosureAnchor|TestReflectPruneNativeMethodFieldAccessAnchor|TestEngineToDocumentHelperWithVerboseInfo)$'
status=0
YAK_REFLECT_PRUNE_REPORT="$ANCHOR_DIR/prune-report.json" \
YAK_REFLECT_GOLDEN_COMPARE="$ANCHOR_DIR/reflect-golden.ndjson" \
  go test -v -count=1 \
  -toolexec="$PRUNE_DIR/reflect-prune-link exec --link $PRUNE_DIR/yak-link --profile on --verbose --" \
  -run "$ANCHOR_PATTERN" \
  ./common/yak || status=$?

echo "--- per-package pruned method report ---"
if [[ -f "$ANCHOR_DIR/prune-report.json" ]]; then
  cat "$ANCHOR_DIR/prune-report.json"
  "$PRUNE_DIR/reflect-prune-link" check-report "$ANCHOR_DIR/prune-report.json" || status=1
else
  echo "missing prune report: $ANCHOR_DIR/prune-report.json" >&2
  status=1
fi
if [[ $status -ne 0 ]]; then
  exit "$status"
fi

echo "==> [6/6] Verify reflection anchors with pruning disabled (--profile off control)"
YAK_REFLECT_GOLDEN_COMPARE="$ANCHOR_DIR/reflect-golden.ndjson" \
  go test -v -count=1 \
  -toolexec="$PRUNE_DIR/reflect-prune-link exec --link $PRUNE_DIR/yak-link --profile off --verbose --" \
  -run "$ANCHOR_PATTERN" \
  ./common/yak
