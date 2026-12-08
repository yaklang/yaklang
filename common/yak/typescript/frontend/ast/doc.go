// Package ast is the TypeScript frontend AST used by yak2ssa.
//
// The node types are mechanically derived from the TypeScript compiler and are
// engine internals; scripts never receive them. This decision lives in a stable
// doc file so regenerating the AST does not drop it.
//
//yak:reflect-deny-pkg
package ast
