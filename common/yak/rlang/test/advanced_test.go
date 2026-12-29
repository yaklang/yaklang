package test

import "testing"

func TestRCollectionsAndIndexing(t *testing.T) {
	checkPrintlnValue(t, `
v <- c(10, 20, 30)
print(v[2])
print(v[[3]])
l <- list(a = 1, b = 2)
print(l$a)
print(l$b)
`, "20", "30", "1", "2")
}

func TestRAggregateArgumentEvaluatedOnce(t *testing.T) {
	checkSyntaxFlow(t, `
sampleValue <- function(x) x
items <- list(item = sampleValue(37))
print(items$item)
`, `sampleValue(* as $arg) as $calls
println(* #-> * as $source)`, map[string][]string{
		"arg": {"37"}, "calls": {"Function-sampleValue(37)"}, "source": {"37"},
	})
}

func TestRBuiltinsStringsAndPipes(t *testing.T) {
	checkPrintlnValue(t, `
print(toupper("ab"))
print(tolower("XY"))
print(nchar("hello"))
print(abs(-5))
print(sqrt(9))
x <- 4 |> paste0("!")
print(x)
y <- 7 |> paste0("?")
print(y)
`, `"AB"`, `"xy"`, "5", "5", "3", `"4!"`, `"7?"`)
}
