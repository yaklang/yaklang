package test

import "testing"

func TestFortranDeclarationInitializers(t *testing.T) {
	checkPrintlnValue(t, `
program main
integer :: a = 2, b = a + 3
real :: r = 1.5
logical :: flag = .true.
print *, a
print *, b
print *, r + 0.5
print *, flag
end program main
`, "2", "5", "2", "true")
}

func TestFortranNegativeStepDoLoop(t *testing.T) {
	checkSyntaxFlowContain(t, `
program main
integer :: total = 0
integer :: i
do i = 3, 1, -1
  total = total + i
end do
print *, total
end program main
`, `println(* #-> * as $source)`, map[string][]string{"source": {"3"}})
}
