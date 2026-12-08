// Package ssa is the Yak SSA intermediate representation.
//
// It is engine internals: the IR objects are reached by yak2ssa and by the SSA
// runtime, never reflected over directly by a Yak script. The script-facing
// wrappers are ssaapi and ssadb, which stay fully reflectable.
//
//yak:reflect-deny-pkg
package ssa
