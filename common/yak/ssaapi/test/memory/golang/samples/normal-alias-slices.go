package main

func runAliasSlices() {
	values := make([]int, 2)
	first := values
	second := values
	first[0] = 5
	_ = second[0]
}
