package main

func outOfBoundsWrite() {
	values := make([]int, 3)
	values[4] = 9
}
