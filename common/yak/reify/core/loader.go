package core

import "context"

// ProbeSize is the number of leading bytes available to format matching.
const ProbeSize = 64

type LoaderInfo struct {
	Kind        Format `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CheckResult is the metadata produced by Loader.Check. It validates a full
// header without building an artifact or decoding instructions.
type CheckResult struct {
	Kind        InputKind       `json:"kind"`
	Format      Format          `json:"format"`
	Target      Target          `json:"target"`
	ObjectType  string          `json:"object_type,omitempty"`
	Sections    int             `json:"sections"`
	Managed     *ManagedSummary `json:"managed,omitempty"`
	Diagnostics []Diagnostic    `json:"diagnostics,omitempty"`
}

// Loader interprets one file format. Kind aligns a loader with a Format; OS and
// architecture are properties of the loaded target, not loader identities.
// Match selects a candidate from a read-only prefix; Check validates the full
// header; Load builds the artifact.
type Loader interface {
	Kind() Format
	Name() string
	Description() string
	Match(prefix []byte) bool
	Check(*ByteReader) (*CheckResult, error)
	Load(context.Context, *ByteReader) (*Artifact, error)
}

// TargetOverrides carries caller-supplied target metadata for headerless
// firmware formats (Raw Binary, Intel HEX, Motorola S-Record). Zero fields
// leave the loader to apply format-provided facts or reject missing required
// parameters with an actionable diagnostic.
type TargetOverrides struct {
	Arch        Architecture
	Bits        int
	ByteOrder   ByteOrder
	BaseAddr    uint64
	HasBaseAddr bool
	Mode        string
}

// LoadOptions selects how much a loader parses and carries explicit target
// metadata for firmware formats that lack a CPU header. The zero value is the
// full profile: symbols, relocations, boundary hints and debug information.
// A caller that only needs the container header and the section map asks for
// the lite profile; an image is then opened without reading .symtab, .rela.*
// or DWARF.
type LoadOptions struct {
	SkipSymbols     bool
	SkipRelocations bool
	SkipHints       bool
	SkipDebug       bool
	SkipLanguage    bool
	Target          TargetOverrides
}

// ProfileLoader is a loader that accepts LoadOptions. A loader that does not
// implement it is always called through Load.
type ProfileLoader interface {
	LoadProfile(context.Context, *ByteReader, LoadOptions) (*Artifact, error)
}

// ProfileChecker is an optional Loader extension that validates a header using
// explicit LoadOptions (for example --arch/--bits/--endian/--base-addr).
type ProfileChecker interface {
	CheckProfile(*ByteReader, LoadOptions) (*CheckResult, error)
}
