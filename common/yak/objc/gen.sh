#!/bin/sh
# ANTLR 4.13.2 codegen for the Objective-C frontend.
# The grammar is a C grammar copy extended with Objective-C rules; MIT/BSD
# attribution stays in the original grammar headers.
# Local grammar support lives in parser/objc_parser_support.go and is not
# touched by regeneration.
set -e
cd "$(dirname "$0")"
rm -f ./parser/*.tokens
rm -f ./parser/*.interp
export YAK_SKIP_SEED_DFA=1
../antlr4util/antlr4 -Dlanguage=Go -package objcparser ./ObjCLexer.g4 ./ObjCParser.g4 -o parser -no-listener -no-visitor
