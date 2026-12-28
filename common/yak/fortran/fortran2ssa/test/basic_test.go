package test

import "testing"

func TestFortranBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
program main
integer :: a, b, c, d
a = 1 + 2 * 3
b = (10 - 4) * 2
c = mod(17, 5)
d = -a
print *, a
print *, b
print *, c
print *, d
print *, 1 < 2 .and. 3 >= 3
print *, 1 == 2 .or. 4 /= 5
print *, "hello"
end program main
`, "7", "12", "2", "-7", "true", "true", `"hello"`)
}

func TestFortranBasicBooleansAndStrings(t *testing.T) {
	checkPrintlnValue(t, `
program main
logical :: flag
character(len=16) :: s
flag = .true.
s = 'a''b'
print *, flag
print *, .not. flag
print *, s
end program main
`, "true", "false", `"a'b"`)
}
