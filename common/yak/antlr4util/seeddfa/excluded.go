//go:build irify_exclude

package seeddfa

import "github.com/yaklang/yaklang/common/yak/ssa"

type Snapshot struct{}

func (*Snapshot) apply([]int32, *ssa.AntlrCache) {}

var C, CPP, CSharp, Go, Java, Kotlin, Rust Snapshot
