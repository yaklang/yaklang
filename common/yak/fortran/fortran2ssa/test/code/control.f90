program control
  integer :: x
  integer :: i
  x = 1
  if (x < 3) then
    x = 7
  else
    x = 0
  end if
  do i = 1, 3
    x = x + i
  end do
  print *, x
end program control
