#!/bin/sh
# Generate common/yak/yakdoc/doc/doc.gob.zst (Yakit autocomplete, `yakdoc` help
# and AI library selection all read it).
#
# Same-source allowlist alignment: when the release linker prunes reflection
# with the keep allowlist (`REFLECT_PRUNE_PROFILE=allowlist`), the generated
# documentation must be filtered with the exact same allowlist, otherwise it
# advertises methods the shipped binary prunes. Set YAK_DOC_REFLECT_ALLOWLIST
# (or pass a path as $2 / YAK_REFLECT_PRUNE_KEEP_FILE) to filter explicitly.
#
# Default (no allowlist active) keeps the stock, unfiltered behaviour so the
# tier2/off pipelines stay byte-identical.
set -e

SHELL_FOLDER=$(dirname "$(readlink -f "$0")")
REPO_ROOT=$(readlink -f "$SHELL_FOLDER/../../../..")
cd "$SHELL_FOLDER" || exit 1

OUT="${1:-$SHELL_FOLDER/../doc/doc.gob.zst}"

ALLOWLIST="${YAK_DOC_REFLECT_ALLOWLIST:-}"
if [ -z "$ALLOWLIST" ] && [ -n "${YAK_REFLECT_PRUNE_KEEP_FILE:-}" ]; then
  ALLOWLIST="$YAK_REFLECT_PRUNE_KEEP_FILE"
fi
if [ -z "$ALLOWLIST" ]; then
  case "$(echo "${REFLECT_PRUNE_PROFILE:-}" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')" in
    allowlist) ALLOWLIST="$REPO_ROOT/tools/reflect-prune-link/keep_allowlist.txt" ;;
  esac
fi

if [ -n "$ALLOWLIST" ]; then
  if [ ! -f "$ALLOWLIST" ]; then
    echo "generate_doc.sh: reflect allowlist not found: $ALLOWLIST" >&2
    exit 1
  fi
  echo "generate_doc.sh: filtering reflect-pruned methods with $ALLOWLIST"
  set -- -reflect-allowlist "$ALLOWLIST" "$OUT"
else
  echo "generate_doc.sh: no reflect allowlist active; generating unfiltered documentation"
  set -- "$OUT"
fi

go run -gcflags=all="-N -l" "$SHELL_FOLDER/generate_doc.go" "$@"
