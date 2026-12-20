package core

import (
	"context"
	"strings"
)

type ParserInfo struct {
	Kind      Architecture `json:"kind"`
	Name      string       `json:"name"`
	Available bool         `json:"available"`
}

// Parser translates one instruction set from machine code into LowIR. Parse
// does not return assembly text; a parser may also implement Disassembler.
// Kind aligns a parser with an Architecture, independent of the file format.
// Available reports whether Parse can decode instructions.
type Parser interface {
	Kind() Architecture
	Name() string
	Available() bool
	Check(Target) error
	Parse(context.Context, ParseRequest) (*ParseResult, error)
}

// ParseRequest describes one code region. Address is the image address of
// Reader offset zero. Reader is a borrowed, region-bounded view; parsers must
// use its relative Bytes/ReadAt methods and must not close it. The reader owns
// byte-order handling, so parsers do not interpret Target.ByteOrder.
type ParseRequest struct {
	Target       Target
	Address      uint64
	Reader       *ByteReader
	Syntax       AsmSyntax
	WithAssembly bool
	// Relocations lists the link-time fixes inside the region. A relocatable
	// object leaves a PC-relative displacement zero and records the target
	// only in a relocation; a parser that reads such a displacement must
	// consult this list, or every branch resolves to the next word.
	Relocations []Relocation
	// LookupRelocations optionally returns relocations at any virtual address
	// in the image (for example, .rodata jump-table entries in an unlinked
	// ET_REL object whose region Relocations list covers only .text).
	LookupRelocations func(address uint64) []Relocation
	// ReadMemory optionally reads bytes from the containing image at a virtual
	// address (for example, read-only jump tables in .rdata/.rodata). Parsers
	// degrade gracefully when it is nil.
	ReadMemory func(address uint64, size int) ([]byte, bool)
	// RawIndirectJumps keeps indirect switch jumps as LowIR OpJump instructions
	// instead of lowering resolved jump tables into equality branch chains.
	// Used by jump-table analyzers that inspect LowIR OpJump directly.
	RawIndirectJumps bool
	// ExtraEntries lists additional reachable code entry addresses inside this
	// region (for example, C++ LSDA landing pads or return targets jumped back
	// to from a split .text.unlikely cold fragment).
	ExtraEntries []uint64
	// NoReturnTargets optionally identifies direct call target addresses known
	// never to return (such as longjmp, abort, exit, __cxa_throw). Parsers use
	// this to avoid treating trailing data or adjacent cold blocks as fallthrough.
	NoReturnTargets map[uint64]bool
}

// AsmSyntax selects the textual assembly dialect. The empty value uses the
// parser default (Intel for AMD64).
type AsmSyntax string

const (
	AsmSyntaxATT   AsmSyntax = "att"
	AsmSyntaxIntel AsmSyntax = "intel"
)

// DisassembleOptions controls optional disassembly rendering.
type DisassembleOptions struct {
	Syntax AsmSyntax
}

type ParseResult struct {
	IR          *LowIR
	Assembly    string
	Diagnostics []Diagnostic
	// Incomplete lists functions that could not be decoded in a multi-function
	// request. One bad function must not discard the rest of the image.
	Incomplete []IncompleteFunction
}

// Disassembly is the textual form of one decoded code region. Text contains
// one instruction per line; callers add their own headers. Instructions is the
// number of decoded instructions.
type Disassembly struct {
	Text         string       `json:"text"`
	Instructions int          `json:"instructions"`
	Diagnostics  []Diagnostic `json:"diagnostics,omitempty"`
	// Lines keeps the one-to-one relation between a text line and the decoded
	// machine instruction it renders. FileOffset is filled by the caller that
	// owns the input image; a parser fills Address, Size, Bytes and Text.
	Lines []DisassemblyLine `json:"lines,omitempty"`
	// Incomplete lists functions that could not be decoded.
	Incomplete []IncompleteFunction `json:"incomplete,omitempty"`
	// BoundaryStats records discovery and budget truncation. A truncated
	// whole-image render is partial, never a silent prefix.
	BoundaryStats BoundaryStats `json:"boundary_stats,omitempty"`
}

// DisassemblyLine is one rendered assembly line and the machine instruction it
// came from.
type DisassemblyLine struct {
	Address    uint64 `json:"address"`
	Size       uint32 `json:"size,omitempty"`
	FileOffset uint64 `json:"file_offset,omitempty"`
	Bytes      []byte `json:"bytes,omitempty"`
	Text       string `json:"text"`
	Function   string `json:"function,omitempty"`
}

// SplitTextLines splits rendered instruction text into lines without the
// trailing newline. A renderer emits exactly one line per decoded instruction.
func SplitTextLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// Disassembler is an optional Parser capability. Parsers without a textual
// disassembly return ErrNoDisassembler through Artifact.
// ArchFactsProvider is implemented by a parser that declares the architecture
// facts of the target it decodes: the frame layout, the register naming and the
// stack guard. A consumer reads these instead of switching on the architecture.
type ArchFactsProvider interface {
	Facts() ArchFacts
}

type Disassembler interface {
	Disassemble(context.Context, ParseRequest) (*Disassembly, error)
}

// IncompleteFunction records a function a batch request could not decode.
type IncompleteFunction struct {
	Address uint64 `json:"address"`
	Name    string `json:"name,omitempty"`
	Error   string `json:"error"`
}

// XrefKind classifies a reference one instruction makes to another address.
type XrefKind string

const (
	XrefRIPRead    XrefKind = "rip_relative_read"
	XrefRIPWrite   XrefKind = "rip_relative_write"
	XrefRIPAddress XrefKind = "rip_relative_address"
	XrefAbsolute   XrefKind = "absolute"
	XrefCall       XrefKind = "call"
	XrefJump       XrefKind = "jump"
)

// Xref is one direct reference decoded from an instruction. A decoder reports
// raw facts only; attribution to a function and confidence live in core/xref.
type Xref struct {
	From        uint64   `json:"from"`
	To          uint64   `json:"to"`
	Kind        XrefKind `json:"kind"`
	Instruction string   `json:"instruction,omitempty"`
	Size        int      `json:"size,omitempty"`
	// Raw is the encoded instruction bytes. A consumer that needs to show the
	// machine code does not have to re-read the region.
	Raw []byte `json:"-"`
}

// XrefRequest describes one code region to scan. Address is the image address
// of Reader offset zero, as in ParseRequest.
type XrefRequest struct {
	Target  Target
	Address uint64
	Reader  *ByteReader
	// Progress is optional. A scanner calls it with the bytes decoded so far
	// and the region size; core/xref throttles the ticks before a caller sees
	// them.
	Progress func(done, total uint64)
	// Targets is optional. When set, a scanner may drop a reference whose
	// target is absent and skip formatting its instruction text. A target
	// query then pays the decoder cost only for the hits it keeps.
	Targets map[uint64]bool
}

// XrefScanner is an optional Parser capability. A parser that can extract
// direct references implements it; core/xref scans each executable section
// through this interface and never decodes instructions itself.
type XrefScanner interface {
	ScanXrefs(context.Context, XrefRequest) ([]Xref, error)
}
