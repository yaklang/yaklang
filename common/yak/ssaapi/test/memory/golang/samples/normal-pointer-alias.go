package main

type Node struct {
	value int
}

func main() {
	n := &Node{value: 1}
	p := n
	p.value = 2
	println(n.value)
}
