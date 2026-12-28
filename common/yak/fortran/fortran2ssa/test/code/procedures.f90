module procedures
contains
  integer function add(a, b)
    integer, intent(in) :: a, b
    add = a + b
  end function add

  subroutine emit(value)
    integer, intent(in) :: value
    print *, value
  end subroutine emit
end module procedures

program main
  use procedures
  integer :: result
  result = add(1, 2)
  call emit(result)
end program main
