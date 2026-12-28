package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestFortranSyntaxFlow(t *testing.T) {
	t.Run("basic dataflow reaches literal", func(t *testing.T) {
		checkSyntaxFlow(t, `
program main
integer :: a
a = 7
print *, a
end program main
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("if and do flow", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
program main
integer :: x
x = 1
if (x < 3) then
  x = 7
end if
do i = 1, 3
  x = x + i
end do
print *, x
end program main
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("subroutine call", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
module m
contains
subroutine show(v)
integer, intent(in) :: v
print *, v
end subroutine show
end module m
program main
use m
call show(9)
end program main
`, `println(* #-> * as $source)`, map[string][]string{"source": {"9"}})
	})
	t.Run("multi file project", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("main.f90", "program main\ninteger :: x\nx = 42\nprint *, x\nend program main\n")
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}}, true, ssaapi.WithLanguage(ssaconfig.FORTRAN))
	})
}
