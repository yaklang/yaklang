#!/bin/sh -e

SSA_TEST_TEMP_HOME=0
if [ -z "${YAKIT_HOME:-}" ]; then
  YAKIT_HOME="$(mktemp -d /tmp/yakit-home.XXXXXX)"
  export YAKIT_HOME
  SSA_TEST_TEMP_HOME=1
fi

cleanup_ssa_test_home() {
  status=$?
  if [ "${SSA_TEST_TEMP_HOME:-0}" = "1" ] && [ -n "${YAKIT_HOME:-}" ] && [ -d "${YAKIT_HOME}" ]; then
    rm -rf "${YAKIT_HOME}"
  fi
  trap - EXIT INT TERM
  exit "$status"
}

trap cleanup_ssa_test_home EXIT INT TERM

echo "Use isolated YAKIT_HOME: ${YAKIT_HOME}"
# Optional Go test arguments allow focused regression checks through the same
# runner. With no arguments the complete SSA suite below remains the default.
if [ "$#" -gt 0 ]; then
  go test "$@"
  exit $?
fi

go run ./common/yak/cmd sync-rule

# Optional go test arguments allow focused regressions through the same setup.
if [ "$#" -gt 0 ]; then
  go test "$@"
  exit "$?"
fi

echo "Start to Test AST to SSA"
echo "Start to Test Yak SSA"
go test -timeout 20s ./common/yak/yak2ssa/test/...
go test -timeout 1m ./common/yak/ssaapi/test/yak

echo "Start to Test Python"
go test -timeout 2m ./common/yak/python/...
go test -timeout 1m ./common/yak/ssaapi/test/python

echo "Start to Test JS"
go test -timeout 1m ./common/yak/ssaapi/test/javascript
go test -timeout 2m ./common/yak/typescript/...

echo "Start to Test Java"
go test -timeout 5m ./common/yak/java/...
go test -timeout 3m ./common/yak/ssaapi/test/java

echo "Start to Test PHP"
go test -timeout 5m ./common/yak/php/...
go test -timeout 2m ./common/yak/ssaapi/test/php

echo "Start to Test Go"
# TODO(timeout-baseline): go2ssa's syntax corpus needs ~50s on a slower
# workstation (measured 2026-11-06, was killed at 30s) and this is unrelated to
# SSA name-pool changes. Raise the budget instead of failing the suite; revisit
# whether the corpus test itself should be split.
go test -timeout 2m ./common/yak/go2ssa/...
go test -timeout 30s ./common/yak/antlr4go/...
go test -timeout 2m ./common/yak/ssaapi/test/golang

echo "Start to Test C"
# TODO(timeout-baseline): the c2ssa/test package parses a large corpus and takes
# 15-35s on a quiet workstation (measured 2026-11-18: 15.5s at baseline commit,
# 31.4s on the C++ branch under load). The old 30s budget fails both trees here.
go test -timeout 5m ./common/yak/c2ssa/...
go test -timeout 30s ./common/yak/antlr4c/...
go test -timeout 2m ./common/yak/ssaapi/test/c

echo "Start to Test C++"
go test -timeout 5m ./common/yak/cpp/...

echo "Start to Test Objective-C"
go test -timeout 5m ./common/yak/objc/...

echo "Start to Test Swift"
go test -timeout 5m ./common/yak/swift/...

echo "Start to Test Lua"
go test -timeout 2m ./common/yak/lua/lua2ssa/test/...

echo "Start to Test Rust"
go test -timeout 2m ./common/yak/rust/rust2ssa/test/...

echo "Start to Test Kotlin"
go test -timeout 2m ./common/yak/kotlin/kotlin2ssa/test/...

echo "Start to Test Scala"
go test -timeout 5m ./common/yak/scala/scala2ssa/test/...

echo "Start to Test Bash"
# Control-flow Phi tests and the syntax corpus live in
# common/yak/bash/bash2ssa/test; the recursive pattern covers both packages.
go test -timeout 2m ./common/yak/bash/bash2ssa/...

echo "Start to Test Perl"
go test -timeout 5m ./common/yak/perl/...

echo "Start to Test Erlang"
go test -timeout 5m ./common/yak/erlang/...

echo "Start to Test Ruby"
go test -timeout 5m ./common/yak/ruby/...

echo "Start to Test R"
go test -timeout 5m ./common/yak/rlang/...

echo "Start to Test Fortran"
go test -timeout 10m ./common/yak/fortran/...

echo "Start to Test SSAAPI"
go test -timeout 20s ./common/utils/pipeline
go test -timeout 20s ./common/utils/dbcache/...
go test -timeout 20s ./common/yak/ssa/...
go test -timeout 1m ./common/yak/ssa_compile
go test -timeout 1m ./common/yak/ssaapi
go test -timeout 1m ./common/yak/ssaapi/ssareducer
go test -timeout 1m ./common/yak/ssaapi/test/ssatest

echo "Start to Test Language Data Flow"
go test -timeout 1m ./common/yak/ssaapi/test/swift
go test -timeout 1m ./common/yak/ssaapi/test/objc
go test -timeout 1m ./common/yak/ssaapi/test/perl
go test -timeout 1m ./common/yak/ssaapi/test/erlang
go test -timeout 1m ./common/yak/ssaapi/test/ruby
go test -timeout 1m ./common/yak/ssaapi/test/rlang
go test -timeout 1m ./common/yak/ssaapi/test/fortran

echo "Start to Test Syntaxflow rule"
go test -p 1 -count=1 -timeout 5m -skip "TestBuildInRule_Verify_DEBUG" ./common/syntaxflow/...

echo "SSA URL"
go test -count=1 -timeout 1m -run ^TestSFURl$ github.com/yaklang/yaklang/common/yak/yakurl

echo "Start to Test SSA-Analyze"
go test -timeout 20s ./common/yak/static_analyzer/test/...
go test -timeout 20s -run TestAnalyzeMustPASS* ./common/coreplugin
go test -timeout 5m ./common/syntaxflow/sfbuildin/...
go test -timeout 1m ./common/yak/ssaapi/test/syntaxflow
# TODO(timeout-baseline): sfanalysis compiles and verifies every builtin rule's
# fixtures; measured 2026-11-25 on this workstation: 67.9s (and 6-12 min under
# load). The 20s budget never covered it off CI. Raise it like the other slow
# steps instead of failing the suite.
go test -v -timeout 5m ./common/syntaxflow/sfanalysis/...

echo "syntaxflow and language grpc"
go test -count=1 -timeout 5m -run TestGRPCMUSTPASS_SyntaxFlow* ./common/yakgrpc/...
go test -count=1 -timeout 5m -run TestGRPCMUSTPASS_LANGUAGE* ./common/yakgrpc/...
go test -v -timeout 5m -run TestGRPCMUSTPASS_SSA* ./common/yakgrpc/...

echo "Start to Test SFWEB"
go test -timeout 4m ./common/sfweb/...
go test -v -timeout 4m ./common/sfweb/...

echo "SyntaxFlow Core"
go test -v -timeout 20s ./common/syntaxflow/tests
go test -v -timeout 20s ./common/syntaxflow/sfdb/...
go test -v -timeout 20s ./common/syntaxflow/sfvm/...

echo "SyntaxFlow Scan"
# Measured baseline on this repo: ~62-64s for the full package (direct
# `go test -count=1 -timeout 5m` runs: 61.6s/62.5s/64.3s). Keep a 3x margin
# so slow CI hosts do not trip the package timeout.
go test -v -timeout 3m ./common/yak/syntaxflow_scan/...
