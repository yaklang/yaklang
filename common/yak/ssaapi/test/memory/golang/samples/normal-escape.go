package main

type box struct {
	value int
}

func makeBox() *box {
	b := &box{value: 1}
	return b
}

func runEscape() {
	_ = makeBox().value
}
