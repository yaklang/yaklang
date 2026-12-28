#!/bin/sh
set -e
cd "$(dirname "$0")"
../../antlr4util/antlr4 -Dlanguage=Go -package perlparser ./Perl.g4 -o parser -no-listener -no-visitor
