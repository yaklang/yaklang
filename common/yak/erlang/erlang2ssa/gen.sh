#!/bin/sh
# ANTLR 4.13.2 codegen for the Erlang frontend.
# Grammar source: antlr/grammars-v4 erlang/ @ eae599d667db4dc2cf5b76a2146800ff568f80bb.
set -e
cd "$(dirname "$0")"
../../antlr4util/antlr4 -Dlanguage=Go -package erlangparser ./Erlang.g4 -o parser -no-listener -no-visitor
