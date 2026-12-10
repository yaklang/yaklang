#!/usr/bin/env bash
# Build yak inside a manylinux2014 container so the binary only needs glibc 2.17+.
# REFLECT_PRUNE_PROFILE selects the release linker reflect-pruning profile
# (on = verified prune set, off = stock linker; default off when unset).
# INLINING_PROFILE selects the tiered-inlining -gcflags profile
# (on = verified cold-package -l set, off/default = stock Go inlining).
# CI steps (checkout, setup-go, actions) must run on the host runner, not in the container.
set -euo pipefail

MANYLINUX_IMAGE="${1:?manylinux image required}"
OUTPUT_BINARY="${2:?output binary required}"
BUILD_TAGS="${3:-gzip_embed}"
YAK_TAG="${4:?yak tag required}"

WORKSPACE="${GITHUB_WORKSPACE:-$(pwd)}"
GOMODCACHE_HOST="${GOMODCACHE:-$(go env GOMODCACHE)}"
# setup-go has already installed the native Linux SDK on both CI runners.
# A non-Linux caller can explicitly provide a matching Linux SDK directory.
GOROOT_HOST="${MANYLINUX_GOROOT:-$(go env GOROOT)}"
GIT_HASH="$(git -C "$WORKSPACE" show -s --format=%H)"
BUILD_TIME="$(git -C "$WORKSPACE" show -s --format=%cd)"

if [[ ! -x "$GOROOT_HOST/bin/go" ]]; then
  echo "Go SDK missing: $GOROOT_HOST/bin/go" >&2
  exit 1
fi

echo "manylinux image: ${MANYLINUX_IMAGE}"
echo "output: ${OUTPUT_BINARY}, tags: ${BUILD_TAGS}, SDK: ${GOROOT_HOST}"

docker run --rm -i \
  -v "${WORKSPACE}:/work" \
  -v "${GOMODCACHE_HOST}:/gomodcache:ro" \
  -v "${GOROOT_HOST}:/usr/local/go:ro" \
  -w /work \
  -e GOROOT=/usr/local/go \
  -e GOTOOLCHAIN=local \
  -e GOMODCACHE=/gomodcache \
  -e GOPATH=/tmp/gopath \
  -e CGO_ENABLED=1 \
  -e BUILD_TAGS="${BUILD_TAGS}" \
  -e OUTPUT_BINARY="${OUTPUT_BINARY}" \
  -e YAK_TAG="${YAK_TAG}" \
  -e GIT_HASH="${GIT_HASH}" \
  -e BUILD_TIME="${BUILD_TIME}" \
  -e REFLECT_PRUNE_PROFILE="${REFLECT_PRUNE_PROFILE:-}" \
  -e INLINING_PROFILE="${INLINING_PROFILE:-}" \
  "${MANYLINUX_IMAGE}" \
  bash -leo pipefail -s <<'EOS'
source /opt/rh/devtoolset-10/enable
case "$(uname -m)" in
  x86_64) EXPECTED_GOARCH=amd64 ;;
  aarch64) EXPECTED_GOARCH=arm64 ;;
  *) echo "unsupported container arch: $(uname -m)" >&2; exit 1 ;;
esac
export PATH=/usr/local/go/bin:$PATH
if [[ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" != "linux/${EXPECTED_GOARCH}" ]]; then
  echo "The mounted Go SDK must target the container host linux/${EXPECTED_GOARCH}" >&2
  exit 1
fi
export CGO_ENABLED=1
export GOMODCACHE=/gomodcache
export GOPATH=/tmp/gopath
GO_VER_STR="$(go version)"
args=(go build -trimpath)
if [ -n "${REFLECT_PRUNE_PROFILE:-}" ] && [ "${REFLECT_PRUNE_PROFILE}" != "off" ] && [ "${REFLECT_PRUNE_PROFILE}" != "none" ]; then
  PRUNE_DIR="$(mktemp -d /tmp/yak-reflect-prune.XXXXXX)"
  echo "Preparing reflect-prune linker (profile=${REFLECT_PRUNE_PROFILE}) in ${PRUNE_DIR}"
  CGO_ENABLED=0 go build -buildvcs=false -o "${PRUNE_DIR}/reflect-prune-link" ./tools/reflect-prune-link
  "${PRUNE_DIR}/reflect-prune-link" prepare -o "${PRUNE_DIR}/yak-link"
  args+=(-toolexec "${PRUNE_DIR}/reflect-prune-link exec --link ${PRUNE_DIR}/yak-link --profile ${REFLECT_PRUNE_PROFILE} --verbose --")
fi
STAMP_INLINING="default"
if [ -n "${INLINING_PROFILE:-}" ] && [ "${INLINING_PROFILE}" != "off" ] && [ "${INLINING_PROFILE}" != "default" ] && [ "${INLINING_PROFILE}" != "none" ]; then
  echo "Resolving tiered-inlining flags (profile=${INLINING_PROFILE})"
  while IFS= read -r flag_line; do
    if [ -n "${flag_line}" ]; then
      args+=("${flag_line}")
    fi
  done < <(CGO_ENABLED=0 go run ./tools/tiered-inlining --profile="${INLINING_PROFILE}")
  STAMP_INLINING="${INLINING_PROFILE}"
fi
if [ -n "${BUILD_TAGS}" ]; then
  args+=(-tags "${BUILD_TAGS}")
fi
# go build keeps only the last occurrence of -ldflags. Pass every linker option
# together, quoting values with spaces inside the linker argument string.
args+=(-ldflags "-s -w -X 'main.goVersion=${GO_VER_STR}' -X 'main.gitHash=${GIT_HASH}' -X 'main.buildTime=${BUILD_TIME}' -X 'main.yakVersion=${YAK_TAG}' -X 'main.inliningProfile=${STAMP_INLINING}'")
args+=(-o "./${OUTPUT_BINARY}" -v common/yak/cmd/yak.go)
echo "Executing: ${args[*]}"
"${args[@]}"
sections="$(readelf --sections --wide "./${OUTPUT_BINARY}")"
if grep -Eq '[[:space:]]\.(symtab|debug_info)[[:space:]]' <<< "$sections"; then
  echo "Unstripped binary: linker -s -w flags did not take effect" >&2
  exit 1
fi
YAKIT_HOME="$(mktemp -d)" "./${OUTPUT_BINARY}" --help >/tmp/yak-build-help.txt
if [ -n "${REFLECT_PRUNE_PROFILE:-}" ] && [ "${REFLECT_PRUNE_PROFILE}" != "off" ] && [ "${REFLECT_PRUNE_PROFILE}" != "none" ]; then
  GATE_HOME="$(mktemp -d)"
  GATE_SCRIPT="${GATE_HOME}/gate.yak"
  cat > "${GATE_SCRIPT}" <<'YAKS'
assert str.ToUpper("yak") == "YAK"
vm = js.New()
v, err = vm.RunString("20 + 22")
die(err)
assert v.ToInteger() == 42
println("REFLECT_PRUNE_GATE_OK")
YAKS
  GATE_LOG="/tmp/yak-reflect-gate.log"
  YAKIT_HOME="${GATE_HOME}" "./${OUTPUT_BINARY}" "${GATE_SCRIPT}" >"${GATE_LOG}" 2>&1
  if ! grep -q "REFLECT_PRUNE_GATE_OK" "${GATE_LOG}" || grep -Eq "initialize database failed|parse error with panic" "${GATE_LOG}"; then
    cat "${GATE_LOG}" >&2
    echo "Reflect-pruned binary failed fresh YAKIT_HOME startup/reflection gate" >&2
    exit 1
  fi
  rm -rf "${GATE_HOME}"
fi
echo "Verified stripped binary and startup inside manylinux2014"
ls -lh "./${OUTPUT_BINARY}"
EOS
