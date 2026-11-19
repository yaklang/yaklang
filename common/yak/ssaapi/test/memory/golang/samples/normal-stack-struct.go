package main

type inner struct {
	a int
	b int
}

type outer struct {
	in  inner
	tag string
}

func runStackStruct() {
	var o outer
	o.in.a = 1
	o.in.b = 2
	o.tag = "x"
	_ = o.in.a + o.in.b + len(o.tag)
}
