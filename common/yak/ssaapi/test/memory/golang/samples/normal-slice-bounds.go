package main

func runSliceBounds() {
	values := []int{10, 20, 30, 40}
	first := values[0]
	last := values[len(values)-1]
	middle := values[1:3]
	matrix := [2][2]int{{1, 2}, {3, 4}}
	sum := first + last + middle[0] + matrix[0][1] + matrix[1][0]
	_ = sum
}
