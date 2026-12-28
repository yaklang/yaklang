#!/bin/sh
set -e
rm -f ./parser/*.tokens ./parser/*.interp
../../antlr4util/antlr4 -Dlanguage=Go -package rubyparser ./RubyLexer.g4 -o parser -no-listener -no-visitor
../../antlr4util/antlr4 -Dlanguage=Go -package rubyparser ./RubyParser.g4 -o parser -no-listener -no-visitor
