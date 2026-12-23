//go:build ssa2llvm_ir_only

package compiler

import (
	"errors"

	"github.com/yaklang/go-llvm"
)

// IR checks run before the generated runtime archives exist. Keep the real
// lowering and LLVM verifier, but fail if a test requests native output.
var errIROnly = errors.New("native output is unavailable with the ssa2llvm_ir_only build tag")

func CompileModuleToAsmSC(llvm.Module, string) error    { return errIROnly }
func CompileModuleToObjectSC(llvm.Module, string) error { return errIROnly }

func CompileObjectToBinarySCTier(objFile, binFile, workDir string, obfArchives, usedModules []string, tier string, extraArgs ...string) error {
	return errIROnly
}

func cacheToolKeyPart(_ *CompileConfig, write func(string)) {
	write("ssa2llvm_ir_only")
}
