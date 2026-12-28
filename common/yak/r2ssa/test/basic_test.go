package test

import "testing"

func TestRBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
a <- 1 + 2 * 3
b <- (10 - 4) * 2
c <- 17 %% 5
d <- -a
print(a)
print(b)
print(c)
print(d)
print(1 < 2 && 3 >= 3)
print(1 == 2 || 4 != 5)
print("hello")
`, "7", "12", "2", "-7", "true", "true", `"hello"`)
}

func TestRBasicBooleansAndStrings(t *testing.T) {
	checkPrintlnValue(t, `
print(TRUE)
print(FALSE)
print(!TRUE)
print(TRUE || FALSE)
print("a\nb")
hash <- "ok"
print(paste0(hash, "!"))
`, "true", "false", "false", "true", `"a\nb"`, "Undefined-paste0(\"ok\",\"!\")")
}
