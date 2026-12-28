#!/bin/sh
set -e
cd "$(dirname "$0")"
../../antlr4util/antlr4 -Dlanguage=Go -package rubyparser ./RubyLexer.g4 -o parser -no-listener -no-visitor
../../antlr4util/antlr4 -Dlanguage=Go -package rubyparser ./RubyParser.g4 -o parser -no-listener -no-visitor
