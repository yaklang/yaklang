package test

import "testing"

func TestErlangGuardsAndPatternClauses(t *testing.T) {
	checkSyntaxFlowContain(t, `
-module(pat).
-export([main/0]).
f({add, A, _B}) when A > 0 -> 10;
f({sub, _A, _B}) -> 20;
f(_) -> 0.
main() ->
  println(f({add, 2, 3})),
  println(f({sub, 9, 4})),
  println(f(other)),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"10", "20", "0"}})
}

func TestErlangMapsAndFunctionReferences(t *testing.T) {
	checkSyntaxFlowContain(t, `
-module(mp).
-export([main/0, add/2]).
add(A, B) -> A + B.
main() ->
  M = #{a => 1, b => 2},
  M2 = maps:put(a, 5, M),
  M3 = M2#{b => 9},
  println(maps:get(a, M2)),
  println(maps:get(b, M)),
  println(maps:get(b, M3)),
  F = fun add/2,
  println(F(4, 6)),
  G = fun(X, Y) -> X * Y end,
  println(G(3, 7)),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"5", "2", "9", "4", "6", "3", "7"}})
}

func TestErlangListPatternsAndComprehension(t *testing.T) {
	checkSyntaxFlowContain(t, `
-module(lp).
-export([main/0, head/1]).
head([H|_]) -> H;
head(_) -> 0.
main() ->
  println(head([7, 8, 9])),
  L = [X * 2 || X <- [1, 2, 3]],
  println(L),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7", "1", "2", "3"}})
}
