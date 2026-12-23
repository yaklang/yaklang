// Package arch provides one parser per instruction-set architecture. Every
// architecture in All decodes machine code into LowIR.
package arch

import (
	"errors"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
	arcimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/arc"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/arm"
	arm64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/arm64"
	bpfimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/bpf"
	cskyimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/csky"
	hexagonimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/hexagon"
	loong64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/loong64"
	mipsimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/mips"
	mips64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/mips64"
	msilimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/msil"
	ppcimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/ppc"
	ppc64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/ppc64"
	riscv32impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/riscv32"
	riscv64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/riscv64"
	s390ximpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/s390x"
	sbpfimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/sbpf"
	sw64impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/sw64"
	tms320c6ximpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/tms320c6x"
	tricoreimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/tricore"
	v850impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/v850"
	wasmimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/wasm"
	x86impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/x86"
	x8616impl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/x86_16"
	xtensaimpl "github.com/yaklang/yaklang/common/yak/reify/loader/arch/xtensa"
)

var ErrDecoderUnavailable = errors.New("instruction decoder is not implemented")

// All returns one registered parser per architecture.
func All() []core.Parser {
	return []core.Parser{
		amd64.Parser{}, x86impl.Parser{}, arm64impl.Parser{}, arm.Parser{},
		riscv64impl.Parser{}, riscv32impl.Parser{},
		ppc64impl.Parser{}, ppcimpl.Parser{},
		mips64impl.Parser{}, mipsimpl.Parser{},
		s390ximpl.Parser{}, loong64impl.Parser{}, x8616impl.Parser{},
		bpfimpl.Parser{}, sbpfimpl.Parser{}, wasmimpl.Parser{},
		xtensaimpl.Parser{}, tricoreimpl.Parser{}, sw64impl.Parser{}, cskyimpl.Parser{},
		v850impl.Parser{}, arcimpl.Parser{}, hexagonimpl.Parser{}, tms320c6ximpl.Parser{},
		msilimpl.Parser{},
	}
}

type rule struct {
	bits  int
	modes []string
}

func checkTarget(target core.Target, kind core.Architecture, spec rule) error {
	if target.Architecture != kind {
		return fmt.Errorf("wanted architecture %s, got %s", kind, target.Architecture)
	}
	if target.Bits != spec.bits {
		return fmt.Errorf("%s requires %d-bit addresses, got %d", kind, spec.bits, target.Bits)
	}
	if target.Mode != "" {
		for _, mode := range spec.modes {
			if target.Mode == mode {
				return nil
			}
		}
		return fmt.Errorf("%s does not support execution mode %q", kind, target.Mode)
	}
	return nil
}

func unavailable(kind core.Architecture) (*core.ParseResult, error) {
	return nil, fmt.Errorf("%w: %s", ErrDecoderUnavailable, kind)
}
