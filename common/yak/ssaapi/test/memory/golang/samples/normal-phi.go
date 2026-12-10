package main

func pick(flag bool) *int {
	left := new(int)
	right := new(int)
	var chosen *int
	if flag {
		chosen = left
	} else {
		chosen = right
	}
	*chosen = 1
	return chosen
}

func runPhi() {
	_ = pick(true)
}
