package test

import "testing"

func TestErlangBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
-module(basic).
-export([main/0]).
main() ->
  A = 1 + 2 * 3,
  B = (10 - 4) * 2,
  C = 17 rem 5,
  D = -A,
  println(A),
  println(B),
  println(C),
  println(D),
  println((1 < 2) and (3 >= 3)),
  println(1 == 2),
  println("hello"),
  ok.
`, "7", "12", "2", "-7", "true", "false", `"hello"`)
}

func TestErlangBasicStringsAndAtoms(t *testing.T) {
	checkPrintlnValue(t, `
-module(str).
-export([main/0]).
main() ->
  S = "a\nb",
  println(S),
  println(true),
  println(false),
  ok.
`, `"a\nb"`, "true", "false")
}
