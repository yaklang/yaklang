package main

func outOfBoundsRead() int {
	values := []int{1, 2, 3}
	return values[4]
}
