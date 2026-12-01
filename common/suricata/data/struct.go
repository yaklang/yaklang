package data

type Matched struct {
	Pos int
	Len int
}

// End returns the first offset after the match.
func (m Matched) End() int {
	return m.Pos + m.Len
}
