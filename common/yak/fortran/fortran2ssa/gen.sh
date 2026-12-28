#!/bin/sh
set -e
rm -f ./parser/*.tokens ./parser/*.interp
../../antlr4util/antlr4 -Dlanguage=Go -package fortranparser ./Fortran.g4 -o parser -no-listener -no-visitor
