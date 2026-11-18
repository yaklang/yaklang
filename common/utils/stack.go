package utils

// Stack is a LIFO container shared by the SSA analysis, the SyntaxFlow VM and
// the frontend builders.
//
// It is slice backed. The previous linked-list form allocated one node per
// Push; a full-core scan pushes tens of millions of times inside the dataflow
// descent, so the nodes were a top allocation site (~22M objects per 5 min
// window) and every one of them had to be traced by the garbage collector.
// A slice keeps the same amortized Push/Pop cost with one allocation per
// growth instead of one per element.
type (
	Stack[T any] struct {
		items   []T
		last    T
		hasLast bool
	}
)

// Create a new stack
func NewStack[T any]() *Stack[T] {
	return &Stack[T]{}
}

// Return the number of items in the stack
func (this *Stack[T]) Len() int {
	return len(this.items)
}

func (this *Stack[T]) Values(sizes ...int) []T {
	size := len(this.items)
	if len(sizes) > 0 {
		size = sizes[0]
	}
	if size < 0 {
		size = 0
	}
	ret := make([]T, 0, size)
	for i := 0; i < size; i++ {
		ret = append(ret, this.PeekN(i))
	}
	return ret
}

func (this *Stack[T]) Free() {
	var zero T
	for i := range this.items {
		this.items[i] = zero
	}
	this.items = this.items[:0]
	this.last = zero
	this.hasLast = false
}

func (this *Stack[T]) Size() int {
	return len(this.items)
}

func (this *Stack[T]) IsEmpty() bool {
	return len(this.items) == 0
}

// View the top item on the stack
func (this *Stack[T]) Peek() T {
	if len(this.items) == 0 {
		var zero T
		return zero
	}
	return this.items[len(this.items)-1]
}

// View the top n item on the stack
func (this *Stack[T]) PeekN(n int) T {
	if n < 0 {
		var zero T
		return zero
	}
	index := len(this.items) - 1 - n
	if index < 0 {
		var zero T
		return zero
	}
	return this.items[index]
}

// Pop the top item of the stack and return it
func (this *Stack[T]) Pop() T {
	if len(this.items) == 0 {
		var zero T
		return zero
	}
	index := len(this.items) - 1
	value := this.items[index]
	var zero T
	this.items[index] = zero
	this.items = this.items[:index]
	this.last = value
	this.hasLast = true
	return value
}

func (this *Stack[T]) HaveLastStackValue() bool {
	return this.hasLast
}

func (this *Stack[T]) LastStackValue() T {
	return this.last
}

// PopN the top item of the stack and return it
func (this *Stack[T]) PopN(n int) []T {
	if len(this.items) == 0 || n <= 0 {
		if n <= 0 {
			return nil
		}
		var zero T
		ret := make([]T, n)
		for i := range ret {
			ret[i] = zero
		}
		return ret
	}
	ret := make([]T, 0, n)
	for i := 0; i < n; i++ {
		ret = append(ret, this.Pop())
	}
	return ret
}

// Push a value onto the top of the stack
func (this *Stack[T]) Push(value T) {
	this.items = append(this.items, value)
}

// CreateShadowStack creates a shadow stack, which can be used to restore the stack to its current state.
// dont pop the top item of the stack.
//
// The current contents are copied so a restore also returns items that were
// popped below the shadow mark, matching the former node-chain behaviour.
func (this *Stack[T]) CreateShadowStack() func() {
	saved := make([]T, len(this.items))
	copy(saved, this.items)
	return func() {
		this.items = append(this.items[:0], saved...)
	}
}

func (this *Stack[T]) ForeachStack(f func(T) bool) {
	for i := 0; i < len(this.items); i++ {
		if !f(this.PeekN(i)) {
			break
		}
		continue
	}
}
