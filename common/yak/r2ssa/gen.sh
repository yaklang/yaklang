#!/bin/sh
# ANTLR 4.13.2 codegen for the R frontend.
set -e
rm -f ./parser/*.tokens ./parser/*.interp ./parser/*.go
../antlr4util/antlr4 -Dlanguage=Go -package rparser ./R.g4 -o parser -no-listener -no-visitor
