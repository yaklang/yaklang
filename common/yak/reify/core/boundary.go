package core

import "context"

// BoundarySource identifies how a function boundary was discovered.
type BoundarySource string

const (
	BoundarySymbol        BoundarySource = "symbol"
	BoundaryEHFrame       BoundarySource = "eh_frame"
	BoundaryFunctionStart BoundarySource = "function_start"
	BoundaryInitArray     BoundarySource = "init_array"
	BoundaryPLT           BoundarySource = "plt"
	BoundaryEntry         BoundarySource = "entry"
	BoundaryCall          BoundarySource = "call_target"
	BoundaryScan          BoundarySource = "scan"
)

// BoundaryConfidence states how much a boundary can be trusted as a function
// start. Metadata sources (symbol, .eh_frame, LC_FUNCTION_STARTS/PDATA) are
// exact; a call target, PLT stub, init pointer or tail-scan hit is a hint.
type BoundaryConfidence string

const (
	BoundaryTrusted BoundaryConfidence = "trusted"
	BoundaryHint    BoundaryConfidence = "hint"
)

// ConfidenceForSource maps a discovery source to its confidence class.
func ConfidenceForSource(source BoundarySource) BoundaryConfidence {
	switch source {
	case BoundarySymbol, BoundaryEHFrame, BoundaryFunctionStart:
		return BoundaryTrusted
	default:
		return BoundaryHint
	}
}

// FunctionBoundary is one recovered function range. Size is resolved after all
// sources have been merged; a zero size means the range ends at the next
// discovered boundary or the executable section end.
type FunctionBoundary struct {
	Address uint64         `json:"address"`
	Size    uint64         `json:"size,omitempty"`
	Name    string         `json:"name,omitempty"`
	Source  BoundarySource `json:"source"`
	// Confidence separates a metadata-backed start from a heuristic hint.
	Confidence BoundaryConfidence `json:"confidence,omitempty"`
	// OriginalSize records the size before a hint boundary was extended to the
	// next trusted boundary. Zero means the size was not extended.
	OriginalSize uint64 `json:"original_size,omitempty"`
	// Extended reports that the size was extended past the scanned hint.
	Extended bool `json:"extended,omitempty"`
	// ExtensionCapped reports that no trusted end existed within the maximum
	// extension, so the size stopped at that maximum instead of the section end.
	ExtensionCapped bool `json:"extension_capped,omitempty"`
	// Mode names the instruction-set execution mode this function uses. ARM
	// carries both the ARM and the Thumb encoding in one image, so the mode is
	// a property of the function, not of the image.
	Mode string `json:"mode,omitempty"`
	// Synthesized marks a selected address that was not a recovered boundary.
	// The decoder starts there anyway and reports a heuristic extent instead
	// of returning an empty body.
	Synthesized bool `json:"synthesized,omitempty"`
}

// BoundaryStats reports discovery counts. Duplicates is the number of
// addresses that were reported by more than one source.
type BoundaryStats struct {
	Symbol        int `json:"symbol"`
	EHFrame       int `json:"eh_frame"`
	FunctionStart int `json:"function_start"`
	InitArray     int `json:"init_array"`
	PLT           int `json:"plt"`
	Entry         int `json:"entry"`
	Call          int `json:"call_target"`
	Scan          int `json:"scan"`
	Duplicates    int `json:"duplicates"`
	// Truncated counts recovered boundaries a scan budget dropped. A non-zero
	// value means the decoded program is a prefix of the image, not all of it.
	Truncated int `json:"truncated,omitempty"`
}

// BoundaryHints carries format facts that help an architecture parser find
// function boundaries. Loaders fill it; they never decode instructions.
type BoundaryHints struct {
	// Context cancels a long boundary scan between functions and during the
	// tail scan. A canceled scan returns the context error; asm2lowir then
	// falls back to symbol boundaries and the caller aborts.
	Context context.Context `json:"-"`

	// ByteOrder is the target's byte order when known by the loader.
	ByteOrder ByteOrder

	// ExecSections lists file-backed executable ranges in image addresses.
	ExecSections []Region

	// Budgeted asks the discoverer to skip the direct-call walk that refines
	// every sized function. A bounded whole-image scan does not need a complete
	// call-target set, and the walk dominates discovery on an image with tens
	// of thousands of symbols.
	Budgeted bool

	// MetadataOnly asks the discoverer to skip every instruction scan (the
	// direct-call walk and the tail scan) and return only boundaries the file
	// metadata proves: symbols, .eh_frame, function starts, init arrays, PLT
	// stubs and the entry. A caller that resolves one known start uses this to
	// avoid walking a whole image for a single function, then falls back to a
	// full discovery when the metadata does not contain the address.
	MetadataOnly bool

	// OpdDescriptors maps a PowerPC ELFv1 function descriptor to the code address
	// it holds. A call reaches the descriptor, and the symbol names the code.
	OpdDescriptors map[uint64]uint64
	// LocalEntryOffset is the distance from a function symbol to the entry a
	// local call targets. PowerPC ELFv2 places it eight bytes after the global
	// entry, past the code that computes the table of contents.
	LocalEntryOffset uint64
	// FunctionStarts lists exact function entry addresses from format metadata
	// (Mach-O LC_FUNCTION_STARTS, PE exports/exception data).
	FunctionStarts []uint64

	// EHFrame is the raw .eh_frame section contents and its image address.
	EHFrame     []byte
	EHFrameAddr uint64

	// InitTargets holds resolved .init_array/.fini_array function pointers.
	InitTargets []uint64

	// PLTTargets holds PLT stub addresses paired with their symbol names.
	PLTTargets []PLTEntry

	// GOTRelocs maps a GOT slot address to the address it resolves to.
	GOTRelocs map[uint64]uint64

	// ModeRegions lists address ranges whose instruction encoding the file
	// format records. ARM images mix ARM and Thumb code, and the linker writes
	// the PLT and .init sections in ARM mode even when .text is Thumb.
	ModeRegions []ModeRegion

	// DefaultMode carries the target's default execution mode (e.g. "thumb" for
	// Cortex-M firmware) so boundary discovery does not fall back to ARM mode
	// when symbol addresses are normalized even addresses.
	DefaultMode string
}

// Err reports why a scan must stop. Nil when no context was supplied.
func (hints BoundaryHints) Err() error {
	if hints.Context == nil {
		return nil
	}
	return hints.Context.Err()
}

// ModeRegion is one address range with a fixed execution mode.
type ModeRegion struct {
	Region
	Mode string
}

// PLTEntry is one PLT stub discovered by a loader.
type PLTEntry struct {
	Address uint64
	Name    string
}

// BoundaryResult is an architecture parser's function discovery output.
type BoundaryResult struct {
	Functions []FunctionBoundary
	Stats     BoundaryStats
}

// BoundaryDiscoverer is an optional Parser capability. Parsers that can split a
// code region into functions implement it; asm2lowir calls it before parsing.
type BoundaryDiscoverer interface {
	DiscoverBoundaries(reader *ByteReader, hints BoundaryHints, image *Image) (BoundaryResult, error)
}

// ContextBoundaryDiscoverer is an optional Parser capability that accepts a
// cancellation context directly for boundary discovery.
type ContextBoundaryDiscoverer interface {
	DiscoverBoundariesWithContext(ctx context.Context, reader *ByteReader, hints BoundaryHints, image *Image) (BoundaryResult, error)
}
