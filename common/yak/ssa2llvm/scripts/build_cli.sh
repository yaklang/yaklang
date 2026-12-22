#!/usr/bin/env bash
set -euo pipefail

# build_cli.sh — Build the ssa2llvm CLI (self-contained, fully static).
#
# This script:
#   1. Calls build_yaklib.sh to prepare the embedded runtime (libyak.a with
#      per-module .text section split, crt objects, static libs, cgo deps)
#   2. Builds the ssa2llvm binary from cmd/ssa2llvm/main.go
#
# The resulting ssa2llvm binary is statically linked and embeds all runtime
# artifacts. At compile time it uses in-process lld (via go-llvm) with
# --gc-sections to produce per-script minimal executables.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SSA2LLVM_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${SSA2LLVM_DIR}/../../.." && pwd)"

# Default output: caller's CWD.
OUT="$(pwd)/ssa2llvm"
GO_LDFLAGS=${GO_LDFLAGS:-"-s -w"}

if [[ $# -ge 2 && "$1" == "-o" ]]; then
  OUT="$2"
  shift 2
fi

cd "${REPO_ROOT}"

# 1. Build the embedded runtime tier ladder (core/net/staticanalyze) so the
# compiler can switch archives by the script's yaklib dependencies. The last
# built tier (staticanalyze by default) also occupies assets/libyak.a and is
# the fallback that can run every script. Set SSA2LLVM_EMBED_TIER=core (or net)
# to use a smaller embedded fallback. No duplicate standalone build/tiers copy
# is written; invoke build_tiers.sh directly if you need one on disk.
echo "[ssa2llvm] building embedded runtime tier ladder..."
"${SSA2LLVM_DIR}/scripts/build_tiers.sh" ""

EMBED_TIER="${SSA2LLVM_EMBED_TIER:-}"
if [[ -n "${EMBED_TIER}" ]]; then
  if ! go run ./common/yak/ssa2llvm/cmd/tiers list | tr ' ' '\n' | grep -qx "${EMBED_TIER}"; then
    echo "[ssa2llvm] ERROR: unknown SSA2LLVM_EMBED_TIER '${EMBED_TIER}'" >&2
    exit 1
  fi
  echo "[ssa2llvm] embedding tier '${EMBED_TIER}' (other tiers stay embedded)"
  SSA2LLVM_TIER="${EMBED_TIER}" bash "${SSA2LLVM_DIR}/scripts/build_yaklib.sh"
fi

# The fallback archive already lives at assets/libyak.a and is recorded as
# EmbeddedTier in manifest_generated.go. The copy under assets/tiers is only
# read for *other* tiers by ReleaseTierTo, so drop the duplicate copy of the
# fallback to keep every embedded test/CLI binary and artifact ~400 MB smaller.
ASSETS_DIR="${SSA2LLVM_DIR}/runtime/embed/assets"
EMBEDDED_TIER="$(sed -n 's/^const EmbeddedTier = "\([^"]*\)"$/\1/p' "${ASSETS_DIR}/manifest_generated.go" | head -n 1)"
if [[ -n "${EMBEDDED_TIER}" && "${EMBEDDED_TIER}" != "custom" ]]; then
  DUP_TIER_ARCHIVE="${ASSETS_DIR}/tiers/${EMBEDDED_TIER}/libyak.a"
  if [[ -f "${DUP_TIER_ARCHIVE}" ]]; then
    rm "${DUP_TIER_ARCHIVE}"
    echo "[ssa2llvm] removed duplicate embedded tier archive ${EMBEDDED_TIER}"
  fi
fi

# 2. Build the ssa2llvm CLI
echo "[ssa2llvm] building static self-contained CLI -> ${OUT}"
CGO_ENABLED=1 go build \
  -ldflags "${GO_LDFLAGS} -extldflags '-static'" \
  -o "${OUT}" \
  ./common/yak/ssa2llvm/cmd/ssa2llvm

echo "[ssa2llvm] done: ${OUT}"
echo "[ssa2llvm] verifying static link..."
if command -v ldd >/dev/null 2>&1; then
  ldd_out="$(ldd "${OUT}" 2>&1 || true)"
  if echo "${ldd_out}" | grep -q "not a dynamic executable"; then
    echo "[ssa2llvm] OK: statically linked"
  else
    echo "[ssa2llvm] WARNING: binary is NOT statically linked:" >&2
    echo "${ldd_out}" >&2
  fi
fi
