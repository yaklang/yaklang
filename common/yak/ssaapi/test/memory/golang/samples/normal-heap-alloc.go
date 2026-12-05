package main

type node struct {
	value int
	next  *node
}

func runHeapAlloc() {
	p := new(int)
	*p = 7
	head := &node{value: *p}
	head.next = &node{value: 8}
	values := make([]int, 4)
	values[0] = 1
	values[3] = 4
	_ = head.next.value + values[0] + values[3]
}
