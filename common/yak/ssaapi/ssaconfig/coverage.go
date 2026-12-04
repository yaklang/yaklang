package ssaconfig

// InputCoverage reports how much of one scan input produced a program. It is a
// generic record, not a binary-only type: any frontend that can enumerate its
// inputs may return one per input, and a frontend that cannot enumerate them
// returns none.
//
// Scanned counts members that produced scannable source, including degraded
// ones. Failed counts members that produced none, such as a class-file version
// the decompiler rejects and replaces with a comment. Excluded counts
// intentional skips. Partial is true when any member failed or was degraded. An
// input that yields no scannable source still returns a record with Scanned 0,
// so a batch scan can name every input it attempted.
type InputCoverage struct {
	Input    string   `json:"input"`
	Language string   `json:"language"`
	Scanned  int      `json:"scanned"`
	Excluded int      `json:"excluded"`
	Failed   int      `json:"failed"`
	Reasons  []string `json:"reasons,omitempty"`
	Partial  bool     `json:"partial"`
}
