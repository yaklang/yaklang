//go:build !irify_exclude

package fortran_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestFortranInterproceduralFlow(t *testing.T) {
	const program = `program demo
  implicit none
  type :: pair
    integer :: item, other
  end type pair
  type(pair) :: data
  integer :: input, left, right
  input = origin()
  left = relay(input)
  right = relay(7)
  data%item = input
  data%other = 7
  call observe(OBSERVED)
contains
  integer function origin()
    origin = 13
  end function origin
  subroutine observe(value)
    integer, intent(in) :: value
  end subroutine observe
  integer function leaf(x)
    integer, intent(in) :: x
    leaf = x + 1
  end function leaf
  integer function relay(x)
    integer, intent(in) :: x
    relay = LEAF(x)
  end function relay
  integer function choose(n, x, y) result(value)
    integer, intent(in) :: n, x, y
    if (n > 0) then
      value = x
    else
      value = y
    end if
  end function choose
  integer function accumulate(n, x) result(total)
    integer, intent(in) :: n, x
    integer :: i
    total = 0
    do i = 1, n
      total = total + leaf(x)
    end do
  end function accumulate
  integer function route(k, x, y) result(value)
    integer, intent(in) :: k, x, y
    select case (k)
    case (1)
      value = 3
    case (2, 4)
      value = x
    case default
      value = y
    end select
  end function route
  integer function read_item(p)
    type(pair), intent(in) :: p
    read_item = p%ITEM
  end function read_item
  integer function read_other(p)
    type(pair), intent(in) :: p
    read_other = p%other
  end function read_other
end program demo
`
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"nested return", "left", true},
		{"sibling call", "right", false},
		{"if true", "choose(1, input, 7)", true},
		{"if false", "choose(0, input, 7)", false},
		{"else return", "choose(0, 7, input)", true},
		{"loop back edge", "accumulate(3, input)", true},
		{"zero iterations", "accumulate(0, input)", false},
		{"select first", "route(1, input, 7)", false},
		{"grouped case", "route(4, input, 7)", true},
		{"case default", "route(9, 7, input)", true},
		{"unselected default", "route(2, 7, input)", false},
		{"derived component", "read_item(data)", true},
		{"unrelated component", "read_other(data)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.FORTRAN, "demo.f90", strings.Replace(program, "OBSERVED", tc.expr, 1), tc.want, flow.Backward, flow.Forward)
		})
	}
}
