#!/bin/sh
# ANTLR 4.13.2 codegen for the Swift frontend.
# Local grammar support lives in parser/swift_parser_support.go and is not
# touched by regeneration.
set -e
cd "$(dirname "$0")"
mkdir -p parser
rm -f ./parser/*.tokens
rm -f ./parser/*.interp
export YAK_SKIP_SEED_DFA=1
../antlr4util/antlr4 -Dlanguage=Go -package swiftparser ./SwiftLexer.g4 ./SwiftParser.g4 -o parser -no-listener -no-visitor
