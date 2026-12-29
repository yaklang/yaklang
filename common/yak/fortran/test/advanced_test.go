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

func TestFortranSelectCaseAndDerivedType(t *testing.T) {
	checkPrintlnValue(t, `
program main
integer :: k
type :: pair
  integer :: item
end type pair
type(pair) :: data
k = 2
data%item = 37
print *, data%item
select case (k)
case (1)
  print *, 23
case (2, 4)
  print *, 47
case default
  print *, 99
end select
end program main
`, "37", "23", "47", "99")
}
