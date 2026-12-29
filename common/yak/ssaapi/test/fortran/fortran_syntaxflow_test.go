//go:build !irify_exclude

package fortran_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestFortranValueFlow(t *testing.T) {
	const program = `
program demo
  implicit none
  integer :: input, item
  input = ORIGIN()
  %s
contains
  integer function origin()
    origin = 13
  end function origin
  integer function pick(first, second) result(answer)
    integer, intent(in) :: first, second
    answer = second
  end function pick
  subroutine observe(value)
    integer, intent(in) :: value
  end subroutine observe
end program demo
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"named result", `call Observe(Pick(7, input))`, true},
		{"unused first parameter", `call observe(pick(input, 7))`, false},
		{"else branch", `item = 5
  if (input > 0) then
    item = 7
  else
    item = input
  endif
  call observe(item)`, true},
		{"overwritten local", `item = input
  item = 7
  call observe(item)`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.FORTRAN, "demo.f90", fmt.Sprintf(program, tc.body), tc.want, flow.Backward, flow.Forward)
		})
	}
}
