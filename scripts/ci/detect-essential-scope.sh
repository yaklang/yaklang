#!/usr/bin/env bash
# Classify changed files into Essential Tests CI units.
# Pure Bash (compatible with Bash 3.2+ and Bash 5.x; no Python required).
#
# Usage:
#   detect-essential-scope.sh [--files-file PATH] [--file PATH]... \
#     [--labels CSV] [--units SPEC] [--force-full] [--github-output PATH]
#
# Units:
#   ipc, resources, ssa, ai, network, core, yakgrpc, coreplugin, startup, slim
set -euo pipefail

ALL_UNITS="ipc resources ssa ai network core yakgrpc coreplugin startup slim anchors"
MAINLINE_GO_UNITS="ssa ai network core yakgrpc coreplugin startup slim anchors"
YAK_BINARY_UNITS="ssa ai network core yakgrpc coreplugin startup slim anchors"

RUN_ipc=0
RUN_resources=0
RUN_ssa=0
RUN_ai=0
RUN_network=0
RUN_core=0
RUN_yakgrpc=0
RUN_coreplugin=0
RUN_startup=0
RUN_slim=0
RUN_anchors=0

REASONS=""
REASON_COUNT=0

usage() {
  cat <<'EOF' >&2
Usage: detect-essential-scope.sh [options]
  --files-file PATH     File containing one changed repo-relative path per line
  --file PATH           Changed repo-relative path (repeatable)
  --labels CSV          Comma-separated PR labels
  --units SPEC          Manual override: all, auto, none, or comma-separated unit names
  --force-full          Force all units to run
  --github-output PATH  Append key=value outputs to GITHUB_OUTPUT file
EOF
  exit 2
}

mark_unit() {
  case "$1" in
    ipc) RUN_ipc=1 ;;
    resources) RUN_resources=1 ;;
    ssa) RUN_ssa=1 ;;
    ai) RUN_ai=1 ;;
    network) RUN_network=1 ;;
    core) RUN_core=1 ;;
    yakgrpc) RUN_yakgrpc=1 ;;
    coreplugin) RUN_coreplugin=1 ;;
    startup) RUN_startup=1 ;;
    slim) RUN_slim=1 ;;
    anchors) RUN_anchors=1 ;;
    *)
      echo "ERROR: unknown unit '$1'; valid units are: all, auto, none, $(echo "$ALL_UNITS" | tr ' ' ',')" >&2
      exit 1
      ;;
  esac
}

mark_units() {
  local u
  for u in "$@"; do
    mark_unit "$u"
  done
}

add_reason() {
  local r="$1"
  # Deduplicate exact reason strings using newline-delimited lookup.
  case "
${REASONS}
" in
    *"
${r}
"*) return 0 ;;
  esac
  if [ -z "$REASONS" ]; then
    REASONS="$r"
  else
    REASONS="${REASONS}
${r}"
  fi
  REASON_COUNT=$((REASON_COUNT + 1))
}

normalize_path() {
  local p="$1"
  # Strip trailing CR, convert backslashes, trim leading/trailing spaces, strip leading ./
  p="${p%$'\r'}"
  p="${p//\\//}"
  p="$(printf '%s' "$p" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
  while [ "${p#./}" != "$p" ]; do
    p="${p#./}"
  done
  printf '%s' "$p"
}

to_lower() {
  printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

has_force_full_label() {
  local raw="$1"
  [ -z "$raw" ] && return 1
  local IFS=','
  local lbl trimmed
  for lbl in $raw; do
    trimmed="$(to_lower "$(printf '%s' "$lbl" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')")"
    case "$trimmed" in
      ci:full|full-essential-tests|run-all-essential-tests)
        FORCE_LABEL_MATCH="$trimmed"
        return 0
        ;;
    esac
  done
  return 1
}

classify_file() {
  local p="$1"
  [ -z "$p" ] && return 0

  case "$p" in
    # 1. Dependency manifests & core workflow/CI definitions -> ALL units.
    go.mod|go.sum|\
    .github/workflows/essential-tests.yml|\
    .github/workflows/essential-cache-warm.yml|\
    .github/workflows/reuse-build.yml|\
    .github/workflows/exp-cross-build.yml|\
    scripts/build_and_install_yak.sh)
      mark_units $ALL_UNITS
      add_reason "core dependency or workflow definition"
      return 0
      ;;
    .github/actions/essential-go-cache|.github/actions/essential-go-cache/*|\
    .github/actions/pre-check|.github/actions/pre-check/*|\
    .github/actions/post-check|.github/actions/post-check/*|\
    .github/actions/run-essential-suite|.github/actions/run-essential-suite/*)
      mark_units $ALL_UNITS
      add_reason "essential CI composite action"
      return 0
      ;;

    # 2. Specific CI/resource scripts before the broad scripts/ci/* fallback.
    scripts/ci/test-ipc-smoke.ps1)
      mark_units ipc
      add_reason "IPC smoke test script"
      return 0
      ;;
    scripts/ci/test-yak-startup.sh)
      mark_units startup
      add_reason "yak startup smoke script"
      return 0
      ;;
    scripts/ci/test-reflect-prune.sh|\
    tools/reflect-prune-link|tools/reflect-prune-link/*|\
    tools/tiered-inlining|tools/tiered-inlining/*)
      mark_units anchors startup slim
      add_reason "reflect-prune / tiered-inlining build anchors"
      return 0
      ;;
    tools|tools/*|.github/scripts|.github/scripts/*)
      mark_units $ALL_UNITS
      add_reason "build tooling or .github/scripts"
      return 0
      ;;
    scripts/ci/configs/ssa.json)
      mark_units ssa
      add_reason "SSA suite config"
      return 0
      ;;
    scripts/ci/configs/utils-core.json|scripts/ci/configs/utils-tooling.json)
      mark_units core
      add_reason "core utils suite config"
      return 0
      ;;
    scripts/generate-compressed-assets.sh|scripts/build-gzip-embed.sh)
      mark_units resources
      add_reason "embedded resource build script"
      return 0
      ;;
    scripts/ci|scripts/ci/*)
      mark_units $ALL_UNITS
      add_reason "CI runner/helper scripts"
      return 0
      ;;

    # 3. Standalone subsystem with dedicated CI and 0 external importers.
    common/yak/ssa2llvm|common/yak/ssa2llvm/*)
      add_reason "isolated ssa2llvm subsystem (covered by ssa2llvm-test.yml, 0 mainline importers)"
      return 0
      ;;

    # 4. Cross-platform IPC endpoint package (0 internal imports; used by cmd & browser).
    common/utils/engineendpoint|common/utils/engineendpoint/*)
      mark_units ipc startup
      add_reason "engine IPC endpoint package"
      return 0
      ;;

    # 5. Embedded resources and resource-backed packages.
    embed|embed/*)
      mark_units $MAINLINE_GO_UNITS resources
      add_reason "embedded assets"
      return 0
      ;;
    common/utils/gzip_embed|common/utils/gzip_embed/*)
      mark_units resources core
      add_reason "gzip_embed archive tooling"
      return 0
      ;;
    common/utils/resources_monitor|common/utils/resources_monitor/*)
      mark_units resources core
      add_reason "resources_monitor package"
      return 0
      ;;
    common/crep|common/crep/*)
      mark_units resources core
      add_reason "crep embedded rules & mustpass"
      return 0
      ;;
    common/thirdparty_bin|common/thirdparty_bin/*)
      mark_units resources core
      add_reason "thirdparty_bin embedded resources"
      return 0
      ;;
    common/syntaxflow/sfbuildin/standards|common/syntaxflow/sfbuildin/standards/*)
      mark_units resources ssa slim
      add_reason "SyntaxFlow embedded standards (also imported by sfdb/slim-gate)"
      return 0
      ;;
    common/syntaxflow/sfdb|common/syntaxflow/sfdb/*)
      mark_units resources ssa slim
      add_reason "SyntaxFlow database & embedded rules"
      return 0
      ;;
    common/ai/aid/aicommon/promptloader|common/ai/aid/aicommon/promptloader/*)
      mark_units resources ai
      add_reason "AI promptloader embedded resources"
      return 0
      ;;

    # 6. Cross-unit AI IoC & test-ownership boundaries before general common/ai/*.
    # - yakscripttools/test contains TestSimpleCrawler_ run in network suite.
    # - aiforge is blank-imported by cvequeryops (core), sfcompletion (ssa),
    #   called by crawlerx/forge (network) and tested in yakgrpc (TestGRPCMUSTPASS_AIForge).
    # - aireducer is called by crawler/js_ai.go (network).
    # - aispec/gateway/plugins_rag/aischedule/aiskillloader register IoC hooks consumed by yakgrpc.
    # - yakgrpc/aihttp (root) & yakgrpc/aivizhttp run their Go tests in test-prepared-yakgrpc;
    #   only yakgrpc/aihttp/tests & yakgrpc/airaghttp are excluded from yakgrpc and run in test-ai.
    # - memfit-cli is imported by common/yak/cmd/yakcmds/memfit.go (core).
    common/ai/aid/aitool/buildinaitools/yakscripttools/test|common/ai/aid/aitool/buildinaitools/yakscripttools/test/*)
      mark_units ai network
      add_reason "AI yakscripttools tests (includes TestSimpleCrawler_ in network suite)"
      return 0
      ;;
    common/ai/aiforge|common/ai/aiforge/*)
      mark_units ai yakgrpc network core ssa
      add_reason "aiforge IoC provider (blank-imported by cve/sfcompletion, used by crawlerx/yakgrpc)"
      return 0
      ;;
    common/aireducer|common/aireducer/*)
      mark_units ai network
      add_reason "aireducer (used by crawler/js_ai)"
      return 0
      ;;
    common/ai/aid/aicommon/aiconfig|common/ai/aid/aicommon/aiconfig/*)
      mark_units ai core
      add_reason "AI aiconfig (registers PostInitDatabaseFunction and imported by yakcmds)"
      return 0
      ;;
    common/ai/aispec|common/ai/aispec/*|\
    common/ai/gateway.go|\
    common/ai/rag/plugins_rag|common/ai/rag/plugins_rag/*|\
    common/ai/aid/aischedule|common/ai/aid/aischedule/*|\
    common/ai/aid/aicommon/aiskillloader|common/ai/aid/aicommon/aiskillloader/*)
      mark_units ai yakgrpc
      add_reason "AI registry/IoC provider consumed by yakgrpc (aispec/plugins_rag/aischedule/aiskillloader)"
      return 0
      ;;
    common/yakgrpc/aihttp/tests|common/yakgrpc/aihttp/tests/*|\
    common/yakgrpc/airaghttp|common/yakgrpc/airaghttp/*)
      mark_units ai
      add_reason "AI HTTP/RAG tests (executed in test-ai)"
      return 0
      ;;
    common/yakgrpc/aihttp|common/yakgrpc/aihttp/*|\
    common/yakgrpc/aivizhttp|common/yakgrpc/aivizhttp/*)
      mark_units ai yakgrpc
      add_reason "yakgrpc aihttp/aivizhttp (root tests execute in test-prepared-yakgrpc)"
      return 0
      ;;
    common/yak/cmd/yakcmds/memfit-cli|common/yak/cmd/yakcmds/memfit-cli/*)
      mark_units ai core
      add_reason "memfit-cli (tested in test-ai and imported by yakcmds in core)"
      return 0
      ;;

    # 7. AI domain.
    common/ai|common/ai/*|\
    common/aiengine|common/aiengine/*|\
    common/aibalanceclient|common/aibalanceclient/*)
      mark_units ai
      add_reason "AI subsystem"
      return 0
      ;;

    # 8. SSA / SyntaxFlow / Language frontends / Reify.
    # Cross-unit IoC boundaries first:
    # - static_analyzer/ssa_option is blank-imported by mcp (core);
    #   static_analyzer/score_rules is blank-imported by yakgrpc (SmokingEvaluatePlugin).
    # - ssaapi/ssaconfig is imported by coreplugin (TestSSAProjectUpdate) and yakgrpc.
    # - antlr4Lua registers Lua operators into yakvm (core).
    common/yak/static_analyzer|common/yak/static_analyzer/*)
      mark_units ssa core yakgrpc slim
      add_reason "static_analyzer IoC rules/options (blank-imported by mcp and yakgrpc)"
      return 0
      ;;
    common/yak/ssaapi/ssaconfig|common/yak/ssaapi/ssaconfig/*)
      mark_units ssa yakgrpc coreplugin slim
      add_reason "ssaconfig (used by SSA, yakgrpc, and coreplugin TestSSAProjectUpdate)"
      return 0
      ;;
    common/yak/antlr4Lua|common/yak/antlr4Lua/*)
      mark_units ssa core slim
      add_reason "antlr4Lua (registers yakvm Lua operators via init)"
      return 0
      ;;
    # common/yak/reify is imported by common/yak/ssaapi/test/memory/lowir (tested in ssa).
    common/yak/reify|common/yak/reify/*|\
    common/yak/ssa|common/yak/ssa/*|\
    common/yak/ssaapi|common/yak/ssaapi/*|\
    common/syntaxflow|common/syntaxflow/*|\
    common/sfweb|common/sfweb/*|\
    common/sfwebrunner|common/sfwebrunner/*|\
    common/yak/syntaxflow_scan|common/yak/syntaxflow_scan/*|\
    common/yak/ssa4analyze|common/yak/ssa4analyze/*|\
    common/yak/ssa_compile|common/yak/ssa_compile/*|\
    common/yak/ssaproject|common/yak/ssaproject/*|\
    common/ssa_bootstrapping|common/ssa_bootstrapping/*|\
    common/codeaudit|common/codeaudit/*|\
    common/sarif|common/sarif/*|\
    common/yak/antlr4yak/lsp|common/yak/antlr4yak/lsp/*|\
    common/yak/java|common/yak/java/*|\
    common/yak/php|common/yak/php/*|\
    common/yak/python|common/yak/python/*|\
    common/yak/typescript|common/yak/typescript/*|\
    common/yak/go2ssa|common/yak/go2ssa/*|\
    common/yak/c2ssa|common/yak/c2ssa/*|\
    common/yak/cpp|common/yak/cpp/*|\
    common/yak/bash|common/yak/bash/*|\
    common/yak/csharp|common/yak/csharp/*|\
    common/yak/lua|common/yak/lua/*|\
    common/yak/rust|common/yak/rust/*|\
    common/yak/kotlin|common/yak/kotlin/*|\
    common/yak/scala|common/yak/scala/*|\
    common/yak/yak2ssa|common/yak/yak2ssa/*|\
    common/yak/antlr4go|common/yak/antlr4go/*|\
    common/yak/antlr4c|common/yak/antlr4c/*|\
    common/yak/antlr4JS|common/yak/antlr4JS/*|\
    common/yak/antlr4util|common/yak/antlr4util/*|\
    common/yak/antlr4thirdparty|common/yak/antlr4thirdparty/*|\
    common/yak/cfamily|common/yak/cfamily/*|\
    common/yak/JS2ssa|common/yak/JS2ssa/*|\
    common/yak/templateLanguage|common/yak/templateLanguage/*)
      mark_units ssa slim
      add_reason "SSA / SyntaxFlow / language frontend subsystem"
      return 0
      ;;

    # 9. Traffic parsing & fixtures (mainline importers verified via import graph).
    common/bin-parser|common/bin-parser/*)
      mark_units core startup
      add_reason "bin-parser (imported by pcapx, tcpmitm, vpnbrute, shark-cli)"
      return 0
      ;;
    common/pcapx|common/pcapx/*)
      mark_units core network ai coreplugin startup
      add_reason "pcapx (imported by suricata, netstackvm, facades, mustpass, ai pcaptools, vulinbox)"
      return 0
      ;;
    internal/trafficfixture|internal/trafficfixture/*)
      mark_units core network yakgrpc
      add_reason "shared traffic fixture store"
      return 0
      ;;

    # 10. gRPC & protobuf layers.
    common/yakgrpc/ypb|common/yakgrpc/ypb/*)
      mark_units $MAINLINE_GO_UNITS
      add_reason "shared protobuf definitions (ypb)"
      return 0
      ;;
    common/yakgrpc/yakit|common/yakgrpc/yakit/*)
      mark_units $MAINLINE_GO_UNITS
      add_reason "shared yakit service/DB layer"
      return 0
      ;;
    common/yakgrpc/register_mcp.go|common/yakgrpc/grpc_mcp*)
      mark_units yakgrpc coreplugin core slim
      add_reason "yakgrpc MCP local-client IoC registration (consumed by common/mcp in core)"
      return 0
      ;;
    common/yakgrpc|common/yakgrpc/*)
      mark_units yakgrpc coreplugin slim
      add_reason "yakgrpc server handlers"
      return 0
      ;;

    # 11. Coreplugin & Vulinbox.
    # vulinbox is started by yaktest/mustpass init() and imported by vulinboxagentclient (core).
    common/vulinbox|common/vulinbox/*|\
    common/vulinboxrunner|common/vulinboxrunner/*)
      mark_units coreplugin core
      add_reason "vulinbox (used by coreplugin and yaktest/mustpass in core)"
      return 0
      ;;
    common/coreplugin|common/coreplugin/*)
      mark_units coreplugin
      add_reason "coreplugin subsystem"
      return 0
      ;;

    # 12. Network / HTTP / Crawler / Browser / TLS IoC.
    common/utils/lowhttp|common/utils/lowhttp/*)
      mark_units network yakgrpc coreplugin core ai
      add_reason "lowhttp foundational HTTP engine"
      return 0
      ;;
    common/utils/tlsutils|common/utils/tlsutils/*)
      mark_units core network yakgrpc coreplugin
      add_reason "tlsutils IoC (registers utils.RegisterDefaultTLSConfigGenerator)"
      return 0
      ;;
    common/netx|common/netx/*)
      mark_units core network yakgrpc coreplugin
      add_reason "netx proxy/DNS dialer layer (used by lowhttp/crawler/yakgrpc/coreplugin)"
      return 0
      ;;
    common/facades|common/facades/*)
      mark_units network core
      add_reason "facades package"
      return 0
      ;;
    common/browser|common/browser/*)
      mark_units network ai core
      add_reason "browser automation & extension bridge"
      return 0
      ;;
    common/yak/httptpl|common/yak/httptpl/*)
      mark_units network core yakgrpc coreplugin
      add_reason "httptpl IoC (registers yaklib.FuzzExports and imported by mutate/mustpass)"
      return 0
      ;;
    common/crawler|common/crawler/*|\
    common/crawlerx|common/crawlerx/*)
      mark_units network coreplugin
      add_reason "crawler / crawlerx subsystem"
      return 0
      ;;

    # 13. Fuzzing / MITM / MCP / HybridScan / Runtime plugin libraries.
    common/fuzztag|common/fuzztag/*|\
    common/fuzztagx|common/fuzztagx/*|\
    common/fuzzx|common/fuzzx/*|\
    common/mutate|common/mutate/*|\
    common/mutate_tests|common/mutate_tests/*|\
    common/minimartian|common/minimartian/*|\
    common/hijack|common/hijack/*|\
    common/hybridscan|common/hybridscan/*|\
    common/har|common/har/*)
      mark_units core yakgrpc coreplugin
      add_reason "fuzzer / MITM / hybrid scan subsystem"
      return 0
      ;;
    common/mcp|common/mcp/*)
      mark_units core yakgrpc
      add_reason "MCP server & CLI conversion"
      return 0
      ;;
    common/fp|common/fp/*)
      mark_units core yakgrpc
      add_reason "fingerprint rules & DB schema (tested by core and yakgrpc)"
      return 0
      ;;
    common/yso|common/yso/*|\
    common/yserx|common/yserx/*|\
    common/gadget|common/gadget/*|\
    common/openapi|common/openapi/*|\
    common/xhtml|common/xhtml/*)
      mark_units core coreplugin
      add_reason "runtime plugin libraries (yso/yserx/gadget/openapi/xhtml used by coreplugin)"
      return 0
      ;;

    # 14. Shared yak test fixtures & CLI commands.
    common/yak/testdata|common/yak/testdata/*)
      mark_units core ai
      add_reason "shared yak test fixtures"
      return 0
      ;;
    common/yak/cmd/yakcmds/ai_focus*)
      mark_units core ai startup slim anchors
      add_reason "yakcmds ai_focus (registers reactloops bundle)"
      return 0
      ;;
    common/yak/cmd/yakcmds/ssacli*)
      mark_units core ssa startup slim anchors
      add_reason "yakcmds ssacli (exercises SSA/SyntaxFlow CLI)"
      return 0
      ;;
    common/yak/cmd|common/yak/cmd/*)
      mark_units core startup slim anchors
      add_reason "yak CLI commands & startup"
      return 0
      ;;

    # 15. Isolated core engine / utility / security modules.
    ci_antiviral_check|ci_antiviral_check/*|\
    common/suricata|common/suricata/*|\
    common/netstackvm|common/netstackvm/*|\
    common/netstack_exports|common/netstack_exports/*|\
    common/chaosmaker|common/chaosmaker/*|\
    common/cve|common/cve/*|\
    common/sca|common/sca/*|\
    common/cybertunnel|common/cybertunnel/*|\
    common/authhack|common/authhack/*|\
    common/twofa|common/twofa/*|\
    common/chunkmaker|common/chunkmaker/*|\
    common/jsonextractor|common/jsonextractor/*|\
    common/markdownextractor|common/markdownextractor/*|\
    common/jsonpath|common/jsonpath/*|\
    common/domainextractor|common/domainextractor/*|\
    common/dockerhttp|common/dockerhttp/*|\
    common/thirdpartyservices|common/thirdpartyservices/*|\
    common/hids|common/hids/*|\
    common/rpa|common/rpa/*|\
    common/lowtun|common/lowtun/*|\
    common/yak/distyak|common/yak/distyak/*|\
    common/yak/cartesian|common/yak/cartesian/*|\
    common/yak/yakurl|common/yak/yakurl/*|\
    common/yak/yakdoc|common/yak/yakdoc/*|\
    common/yak/yaktest|common/yak/yaktest/*|\
    common/yak/antlr4nasl|common/yak/antlr4nasl/*|\
    common/yak/interactive_debugger|common/yak/interactive_debugger/*|\
    common/yak/contextmenu|common/yak/contextmenu/*|\
    common/vulinboxagentclient|common/vulinboxagentclient/*|\
    common/vulinboxagentproto|common/vulinboxagentproto/*|\
    common/finscan|common/finscan/*|\
    common/synscan|common/synscan/*|\
    common/synscanx|common/synscanx/*|\
    common/subdomain|common/subdomain/*|\
    common/tcpmitm|common/tcpmitm/*|\
    common/vpn|common/vpn/*|\
    common/vpnbrute|common/vpnbrute/*|\
    common/brute|common/brute/*|\
    common/sshutil|common/sshutil/*|\
    common/s5|common/s5/*|\
    common/wsm|common/wsm/*|\
    common/amap|common/amap/*|\
    common/imcontrol|common/imcontrol/*|\
    common/omnisearch|common/omnisearch/*|\
    common/screcorder|common/screcorder/*|\
    common/simulator|common/simulator/*|\
    common/geo|common/geo/*|\
    common/ja3|common/ja3/*|\
    common/notify|common/notify/*|\
    common/pluginbundle|common/pluginbundle/*|\
    common/cuckoo|common/cuckoo/*|\
    common/iiop|common/iiop/*|\
    common/t3|common/t3/*|\
    common/binx|common/binx/*|\
    common/filter|common/filter/*|\
    common/guard|common/guard/*|\
    common/javascript|common/javascript/*|\
    common/mediautils|common/mediautils/*|\
    common/mimetype|common/mimetype/*|\
    common/mq|common/mq/*|\
    common/systemd|common/systemd/*|\
    common/yakdocument|common/yakdocument/*|\
    common/utils/bruteutils|common/utils/bruteutils/*|\
    common/utils/pingutil|common/utils/pingutil/*|\
    common/utils/xml2|common/utils/xml2/*|\
    common/utils/ziputil|common/utils/ziputil/*|\
    common/utils/zipx|common/utils/zipx/*|\
    common/utils/imageutils|common/utils/imageutils/*|\
    common/utils/dot|common/utils/dot/*|\
    common/utils/linktable|common/utils/linktable/*|\
    common/utils/yakgit|common/utils/yakgit/*|\
    common/utils/suspect|common/utils/suspect/*|\
    common/utils/bizhelper|common/utils/bizhelper/*|\
    common/utils/textvalidate|common/utils/textvalidate/*|\
    common/utils/cli|common/utils/cli/*|\
    common/utils/omap|common/utils/omap/*|\
    common/utils/atomicbool|common/utils/atomicbool/*|\
    common/utils/appconfig|common/utils/appconfig/*|\
    common/utils/dbcache|common/utils/dbcache/*|\
    common/utils/memedit|common/utils/memedit/*|\
    common/utils/dnsutil|common/utils/dnsutil/*|\
    common/utils/hostsparser|common/utils/hostsparser/*|\
    common/utils/arptable|common/utils/arptable/*|\
    common/utils/htmlquery|common/utils/htmlquery/*|\
    common/utils/jq|common/utils/jq/*|\
    common/utils/jsonquery|common/utils/jsonquery/*|\
    common/utils/jsonstream|common/utils/jsonstream/*|\
    common/utils/mailutil|common/utils/mailutil/*|\
    common/utils/pop3|common/utils/pop3/*|\
    common/utils/redis|common/utils/redis/*|\
    common/utils/smb|common/utils/smb/*|\
    common/utils/sasl|common/utils/sasl/*|\
    common/utils/pty|common/utils/pty/*|\
    common/utils/subprocess|common/utils/subprocess/*|\
    common/utils/sysproc|common/utils/sysproc/*|\
    common/utils/bot|common/utils/bot/*|\
    common/utils/dingrobot|common/utils/dingrobot/*|\
    common/utils/larkrobot|common/utils/larkrobot/*|\
    common/utils/workwxrobot|common/utils/workwxrobot/*|\
    common/utils/ffmpegutils|common/utils/ffmpegutils/*|\
    common/utils/whisperutils|common/utils/whisperutils/*|\
    common/utils/pandocutils|common/utils/pandocutils/*|\
    common/utils/webextractor|common/utils/webextractor/*|\
    common/utils/webforest|common/utils/webforest/*|\
    common/utils/ssdeep|common/utils/ssdeep/*|\
    common/utils/fileparser|common/utils/fileparser/*|\
    common/utils/extrafp|common/utils/extrafp/*|\
    common/utils/pcapfix|common/utils/pcapfix/*|\
    common/utils/tcpreverse|common/utils/tcpreverse/*|\
    common/utils/damenggorm|common/utils/damenggorm/*|\
    common/utils/grpc_auth|common/utils/grpc_auth/*|\
    common/utils/grpc_recovery|common/utils/grpc_recovery/*|\
    common/utils/healthinfo|common/utils/healthinfo/*|\
    common/utils/pprofutils|common/utils/pprofutils/*|\
    common/utils/diagnostics|common/utils/diagnostics/*|\
    common/utils/backup|common/utils/backup/*|\
    common/utils/license|common/utils/license/*|\
    common/utils/configtest|common/utils/configtest/*|\
    common/utils/spacengine|common/utils/spacengine/*|\
    common/utils/gomodsrc|common/utils/gomodsrc/*|\
    common/utils/workflowdag|common/utils/workflowdag/*|\
    common/utils/reducer|common/utils/reducer/*|\
    common/utils/regen|common/utils/regen/*|\
    common/utils/yakxml|common/utils/yakxml/*|\
    common/utils/xmlfmt|common/utils/xmlfmt/*|\
    common/utils/yakunquote|common/utils/yakunquote/*|\
    common/utils/shlex|common/utils/shlex/*|\
    common/utils/shellmeta|common/utils/shellmeta/*|\
    common/utils/dateparse|common/utils/dateparse/*|\
    common/utils/jodatime|common/utils/jodatime/*|\
    common/utils/fuzzy|common/utils/fuzzy/*|\
    common/utils/glob|common/utils/glob/*|\
    common/utils/graph|common/utils/graph/*|\
    common/utils/algorithm|common/utils/algorithm/*|\
    common/utils/big|common/utils/big/*|\
    common/utils/bs4|common/utils/bs4/*|\
    common/utils/bufpipe|common/utils/bufpipe/*|\
    common/utils/chanx|common/utils/chanx/*|\
    common/utils/comparer|common/utils/comparer/*|\
    common/utils/asynchelper|common/utils/asynchelper/*|\
    common/utils/limitedmap|common/utils/limitedmap/*|\
    common/utils/memfile|common/utils/memfile/*|\
    common/utils/mfreader|common/utils/mfreader/*|\
    common/utils/jreader|common/utils/jreader/*|\
    common/utils/mixer|common/utils/mixer/*|\
    common/utils/multipart|common/utils/multipart/*|\
    common/utils/permutil|common/utils/permutil/*|\
    common/utils/pipeline|common/utils/pipeline/*|\
    common/utils/privileged|common/utils/privileged/*|\
    common/utils/progresswriter|common/utils/progresswriter/*|\
    common/utils/regexp-utils|common/utils/regexp-utils/*|\
    common/utils/sched|common/utils/sched/*|\
    common/utils/umask|common/utils/umask/*)
      mark_units core
      add_reason "core engine / utility / security module"
      return 0
      ;;

    # 16. Shared filesystem / codec layer (also imported by gzip_embed).
    common/utils/filesys|common/utils/filesys/*|\
    common/yak/yaklib/codec|common/yak/yaklib/codec/*)
      mark_units $MAINLINE_GO_UNITS resources
      add_reason "shared filesystem / codec layer (also used by gzip_embed)"
      return 0
      ;;

    # 17. Core shared Go foundation -> mainline Go units + resources
    # (engineendpoint has 0 internal imports, so ipc-smoke is not needed).
    common/yak/yaklib|common/yak/yaklib/*|\
    common/yak/antlr4yak|common/yak/antlr4yak/*|\
    common/yak/yaklang|common/yak/yaklang/*|\
    common/yak/yakscript|common/yak/yakscript/*|\
    common/schema|common/schema/*|\
    common/consts|common/consts/*|\
    common/log|common/log/*|\
    common/spec|common/spec/*|\
    common/gmsm|common/gmsm/*|\
    common/go-funk|common/go-funk/*|\
    common/urfavecli|common/urfavecli/*|\
    common/xlic|common/xlic/*|\
    common/third_party|common/third_party/*|\
    common/mockey|common/mockey/*|\
    common/utils/embeddedfs|common/utils/embeddedfs/*|\
    common/utils/netutil|common/utils/netutil/*|\
    common/utils/network|common/utils/network/*|\
    common/utils/yakitenv|common/utils/yakitenv/*|\
    common/utils/orderedmap|common/utils/orderedmap/*|\
    common/utils/orderedyaml|common/utils/orderedyaml/*|\
    common/utils/workpool|common/utils/workpool/*|\
    common/utils/memorybudget|common/utils/memorybudget/*)
      mark_units $MAINLINE_GO_UNITS resources
      add_reason "core Go foundation package"
      return 0
      ;;

    # 18. Direct files in root common/yak/ or root common/utils/.
    common/yak/*/*)
      # Unrecognized subdir under common/yak -> fall through to fallback below.
      ;;
    common/yak/*)
      mark_units $MAINLINE_GO_UNITS
      add_reason "root common/yak package"
      return 0
      ;;
    common/utils/*/*)
      # Unrecognized subdir under common/utils -> fall through to fallback below.
      ;;
    common/utils/*)
      mark_units $MAINLINE_GO_UNITS resources
      add_reason "root common/utils package"
      return 0
      ;;

    # 19. Documentation / non-essential repo metadata.
    docs|docs/*|\
    .github/ISSUE_TEMPLATE|.github/ISSUE_TEMPLATE/*|\
    .github/PULL_REQUEST_TEMPLATE|.github/PULL_REQUEST_TEMPLATE/*|\
    README.md|README_EN.md|LICENSE|.gitignore|Makefile)
      add_reason "documentation / non-essential repo metadata"
      return 0
      ;;
  esac

  # Conservative fallback: any unrecognized path triggers all units so newly
  # added top-level packages never silently bypass CI.
  mark_units $ALL_UNITS
  add_reason "unclassified path fallback (${p})"
}

parse_manual_units() {
  local spec
  spec="$(to_lower "$(printf '%s' "$1" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')")"
  if [ -z "$spec" ] || [ "$spec" = "all" ]; then
    mark_units $ALL_UNITS
    return 0
  fi
  if [ "$spec" = "none" ]; then
    return 0
  fi
  local IFS=','
  local token trimmed
  for token in $spec; do
    trimmed="$(printf '%s' "$token" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
    [ -z "$trimmed" ] && continue
    if [ "$trimmed" = "all" ]; then
      mark_units $ALL_UNITS
      return 0
    fi
    mark_unit "$trimmed"
  done
}

# Parse CLI arguments
FILES_FILE=""
CLI_FILES=""
LABELS=""
MANUAL_UNITS=""
FORCE_FULL=0
GITHUB_OUTPUT_FILE=""

while [ $# -gt 0 ]; do
  case "$1" in
    --files-file)
      [ $# -ge 2 ] || usage
      FILES_FILE="$2"
      shift 2
      ;;
    --file)
      [ $# -ge 2 ] || usage
      if [ -z "$CLI_FILES" ]; then
        CLI_FILES="$2"
      else
        CLI_FILES="${CLI_FILES}
$2"
      fi
      shift 2
      ;;
    --labels)
      [ $# -ge 2 ] || usage
      LABELS="$2"
      shift 2
      ;;
    --units)
      [ $# -ge 2 ] || usage
      MANUAL_UNITS="$2"
      shift 2
      ;;
    --force-full)
      FORCE_FULL=1
      shift
      ;;
    --github-output)
      [ $# -ge 2 ] || usage
      GITHUB_OUTPUT_FILE="$2"
      shift 2
      ;;
    -h|--help)
      usage
      ;;
    *)
      echo "ERROR: unknown argument: $1" >&2
      usage
      ;;
  esac
done

MANUAL_LOWER="$(to_lower "$(printf '%s' "$MANUAL_UNITS" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')")"
FORCE_LABEL_MATCH=""

if [ -n "$MANUAL_LOWER" ] && [ "$MANUAL_LOWER" != "auto" ]; then
  parse_manual_units "$MANUAL_LOWER"
  add_reason "manual units override: ${MANUAL_UNITS}"
elif [ "$FORCE_FULL" -eq 1 ]; then
  mark_units $ALL_UNITS
  add_reason "force_full requested"
elif has_force_full_label "$LABELS"; then
  mark_units $ALL_UNITS
  add_reason "PR label override: ${FORCE_LABEL_MATCH}"
else
  # Gather file paths from --file, --files-file, or stdin (when piped).
  FILE_COUNT=0
  if [ -n "$CLI_FILES" ]; then
    while IFS= read -r raw_line; do
      norm="$(normalize_path "$raw_line")"
      if [ -n "$norm" ]; then
        classify_file "$norm"
        FILE_COUNT=$((FILE_COUNT + 1))
      fi
    done <<EOF
$CLI_FILES
EOF
  fi

  if [ -n "$FILES_FILE" ]; then
    while IFS= read -r raw_line || [ -n "$raw_line" ]; do
      norm="$(normalize_path "$raw_line")"
      if [ -n "$norm" ]; then
        classify_file "$norm"
        FILE_COUNT=$((FILE_COUNT + 1))
      fi
    done < "$FILES_FILE"
  elif [ -z "$CLI_FILES" ] && [ ! -t 0 ]; then
    while IFS= read -r raw_line || [ -n "$raw_line" ]; do
      norm="$(normalize_path "$raw_line")"
      if [ -n "$norm" ]; then
        classify_file "$norm"
        FILE_COUNT=$((FILE_COUNT + 1))
      fi
    done
  fi

  if [ "$FILE_COUNT" -eq 0 ]; then
    mark_units $ALL_UNITS
    add_reason "empty changed-file list fallback -> all units"
  fi
fi

# Derived IoC / build-tag dependencies (skipped only on explicit manual --units):
# - yak binary boots RegisterPostInitDatabaseFunction hooks from ai, coreplugin,
#   yakgrpc, core, etc. -> prepared-startup guards engine boot across all yak units.
# - slim-gate (-tags irify_exclude) transitively compiles yakgrpc + yakcmds + sfdb
#   (including ai, coreplugin, crawler, httptpl, standards, engineendpoint).
if [ -z "$MANUAL_LOWER" ] || [ "$MANUAL_LOWER" = "auto" ]; then
  if [ "$RUN_core" -eq 1 ] || [ "$RUN_network" -eq 1 ] || [ "$RUN_ssa" -eq 1 ] || \
     [ "$RUN_ai" -eq 1 ] || [ "$RUN_yakgrpc" -eq 1 ] || [ "$RUN_coreplugin" -eq 1 ]; then
    RUN_startup=1
    RUN_slim=1
  fi
  if [ "$RUN_startup" -eq 1 ] && [ "$RUN_ipc" -eq 1 ]; then
    # engineendpoint is also compiled by yakcmds under -tags irify_exclude.
    RUN_slim=1
  fi
fi

# Compute aggregate outputs
SELECTED_UNITS=""
NEEDS_YAK="false"
ANY_UNIT="false"

for u in $ALL_UNITS; do
  eval "val=\$RUN_${u}"
  if [ "$val" -eq 1 ]; then
    ANY_UNIT="true"
    if [ -z "$SELECTED_UNITS" ]; then
      SELECTED_UNITS="$u"
    else
      SELECTED_UNITS="${SELECTED_UNITS},${u}"
    fi
  fi
done
[ -z "$SELECTED_UNITS" ] && SELECTED_UNITS="none"

for u in $YAK_BINARY_UNITS; do
  eval "val=\$RUN_${u}"
  if [ "$val" -eq 1 ]; then
    NEEDS_YAK="true"
    break
  fi
done

# Format up to 8 reasons on a single line for summaries and GITHUB_OUTPUT.
SCOPE_SUMMARY=""
shown=0
if [ -n "$REASONS" ]; then
  while IFS= read -r r; do
    [ -z "$r" ] && continue
    if [ "$shown" -lt 8 ]; then
      if [ -z "$SCOPE_SUMMARY" ]; then
        SCOPE_SUMMARY="$r"
      else
        SCOPE_SUMMARY="${SCOPE_SUMMARY}; ${r}"
      fi
      shown=$((shown + 1))
    fi
  done <<EOF
$REASONS
EOF
  if [ "$REASON_COUNT" -gt 8 ]; then
    SCOPE_SUMMARY="${SCOPE_SUMMARY} (+$((REASON_COUNT - 8)) more)"
  fi
fi

if [ -n "$GITHUB_OUTPUT_FILE" ]; then
  {
    for u in $ALL_UNITS; do
      eval "val=\$RUN_${u}"
      if [ "$val" -eq 1 ]; then
        echo "run_${u}=true"
      else
        echo "run_${u}=false"
      fi
    done
    echo "needs_yak=${NEEDS_YAK}"
    echo "any_unit=${ANY_UNIT}"
    echo "selected_units=${SELECTED_UNITS}"
    echo "scope_summary=${SCOPE_SUMMARY}"
  } >> "$GITHUB_OUTPUT_FILE"
fi

echo "Selected units: ${SELECTED_UNITS}"
echo "Needs yak build: ${NEEDS_YAK}"
echo "Scope reasons: ${SCOPE_SUMMARY}"
