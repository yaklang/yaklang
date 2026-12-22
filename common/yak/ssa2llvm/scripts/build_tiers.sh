#!/usr/bin/env bash
set -euo pipefail

# build_tiers.sh — Build every rung of the runtime tier ladder.
#
# A tier is a libyak.a built with a smaller yaklib module set, so the Go linker
# drops the unused modules' metadata (pclntab, type descriptors, itabs) as well
# as their code. Link-time pruning cannot do this: it edits an archive the Go
# linker has already finished with. See runtime/tiers for the ladder and
# docs/article-link-time-pruning.md for the measurements.
#
# Usage:
#   scripts/build_tiers.sh [output-dir|""]     # default: build/tiers
#
# Output layout, which is what SSA2LLVM_TIER_DIR expects:
#   <output-dir>/core/libyak.a
#   <output-dir>/net/libyak.a
#   <output-dir>/staticanalyze/libyak.a
#
# Every build also writes the archives into runtime/embed/assets/tiers for the
# self-contained compiler. Pass an empty output-dir to skip the standalone
# ladder copy (build_cli.sh uses only the embedded copies).
#
# Each tier build overwrites runtime/embed/assets/, so the tier built last is
# the one a subsequent `go build` embeds. The ladder is built smallest-first and
# the largest tier must cover every module a script can ask for, so ending on it
# leaves the tree in the right state for a normal build.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SSA2LLVM_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${SSA2LLVM_DIR}/../../.." && pwd)"

if [[ $# -ge 1 ]]; then
  OUT_DIR="$1"
else
  OUT_DIR="${REPO_ROOT}/build/tiers"
fi
if [[ -n "${OUT_DIR}" ]]; then
  mkdir -p "${OUT_DIR}"
  # build_yaklib.sh chdirs into runtime_go, so a relative OUT_DIR would publish
  # tiers under the wrong directory. Resolve it to an absolute path up front.
  OUT_DIR="$(cd "${OUT_DIR}" && pwd)"
fi

cd "${REPO_ROOT}"
TIER_LIST="$(go run ./common/yak/ssa2llvm/cmd/tiers list)"

for tier in ${TIER_LIST}; do
  echo "[tiers] building tier '${tier}'..."
  if [[ -n "${OUT_DIR}" ]]; then
    SSA2LLVM_TIER="${tier}" SSA2LLVM_TIER_OUT="${OUT_DIR}" \
      bash "${SCRIPT_DIR}/build_yaklib.sh"
  else
    SSA2LLVM_TIER="${tier}" bash "${SCRIPT_DIR}/build_yaklib.sh"
  fi
done

if [[ -n "${OUT_DIR}" ]]; then
  # Every rung must ship an archive on disk: the compiler falls back to the
  # next larger tier only when the wanted one is missing, so a silently absent
  # tier would turn into a wrong-archive link instead of a build error.
  for tier in ${TIER_LIST}; do
    archive="${OUT_DIR}/${tier}/libyak.a"
    if [ ! -s "${archive}" ]; then
      echo "[tiers] ERROR: tier '${tier}' produced no ${archive}" >&2
      exit 1
    fi
  done

  echo "[tiers] ladder built in ${OUT_DIR}:"
  for tier in ${TIER_LIST}; do
    printf '[tiers]   %-6s %s\n' "${tier}" "$(du -h "${OUT_DIR}/${tier}/libyak.a" | cut -f1)"
  done
  echo "[tiers] embedded assets now hold the last tier built ($(echo ${TIER_LIST} | awk '{print $NF}'))"
  echo "[tiers] point the compiler at the ladder with: export SSA2LLVM_TIER_DIR=${OUT_DIR}"
else
  echo "[tiers] embedded ladder built for tiers: ${TIER_LIST}"
fi
