package project

import (
	"time"
)

// Layer names a derived view of one function. Layers materialise on demand and
// stay in the project database until the analyzer or loader version changes.
type Layer uint8

const (
	// LayerAssembly is the disassembly text with one indexed row per
	// instruction address.
	LayerAssembly Layer = 1 << iota
	// LayerLowIR is the architecture-neutral LowIR for one function.
	LayerLowIR
	// LayerSource is the rendered pseudo-source. It is the optional view: it
	// costs more to rebuild and is only stored when an API caller asks for it.
	LayerSource
)

func (l Layer) String() string {
	switch l {
	case LayerAssembly:
		return "assembly"
	case LayerLowIR:
		return "lowir"
	case LayerSource:
		return "source"
	default:
		return "unknown"
	}
}

// ProjectInfo is the project-level metadata row.
type ProjectInfo struct {
	ProjectID       string    `json:"project_id"`
	SchemaVersion   int       `json:"schema_version"`
	AnalyzerVersion string    `json:"analyzer_version"`
	LoaderVersion   string    `json:"loader_version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// BinaryInfo is the base-layer record for the imported binary.
type BinaryInfo struct {
	ID              int64     `json:"-"`
	SHA256          string    `json:"sha256"`
	Filename        string    `json:"filename"`
	SourcePath      string    `json:"source_path"`
	SourceSize      int64     `json:"source_size"`
	SourceMTimeNS   int64     `json:"source_mtime_ns"`
	SourceSample    string    `json:"source_sample_sha256,omitempty"`
	Format          string    `json:"format"`
	Kind            string    `json:"kind"`
	Architecture    string    `json:"architecture"`
	OS              string    `json:"os"`
	Bits            int       `json:"bits"`
	ByteOrder       string    `json:"byte_order"`
	ObjectType      string    `json:"object_type,omitempty"`
	ImageBase       uint64    `json:"image_base"`
	EntryAddress    uint64    `json:"entry_address,omitempty"`
	HasEntry        bool      `json:"has_entry"`
	ImportedAt      time.Time `json:"imported_at"`
	ImportMillis    int64     `json:"import_millis"`
	SectionCount    int64     `json:"section_count"`
	SymbolCount     int64     `json:"symbol_count"`
	FunctionCount   int64     `json:"function_count"`
	RelocationCount int64     `json:"relocation_count"`
}

// Section is one file-backed or zero-fill image section.
type Section struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	FileOffset     uint64 `json:"file_offset"`
	FileSize       uint64 `json:"file_size"`
	VirtualAddress uint64 `json:"virtual_address"`
	MemorySize     uint64 `json:"memory_size"`
	Flags          uint64 `json:"flags"`
	Writable       bool   `json:"writable"`
	Executable     bool   `json:"executable"`
}

// Symbol is one entry of the format symbol table.
type Symbol struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Mangled    string `json:"mangled,omitempty"`
	Address    uint64 `json:"address"`
	Size       uint64 `json:"size,omitempty"`
	Kind       string `json:"kind"`
	Imported   bool   `json:"imported"`
	Library    string `json:"library,omitempty"`
	Source     string `json:"source,omitempty"`
	Convention string `json:"convention,omitempty"`
	Identity   string `json:"identity,omitempty"`
}

// Function is one candidate function boundary recovered from base metadata.
// Size is clamped to the containing section so a lazy parse always stays
// inside file-backed bytes.
type Function struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Mangled      string `json:"mangled,omitempty"`
	Address      uint64 `json:"address"`
	Size         uint64 `json:"size"`
	Boundary     string `json:"boundary,omitempty"`
	SymbolSource string `json:"symbol_source,omitempty"`
	SelectedBy   string `json:"selected_by"`
	// Parsed reports whether a layer is already materialised. It is filled by
	// list queries and by lazy reads, not stored as a column.
	Parsed FunctionParsed `json:"parsed"`
}

// FunctionParsed reports materialised layers for a function.
type FunctionParsed struct {
	Assembly bool `json:"assembly"`
	LowIR    bool `json:"lowir"`
	Source   bool `json:"source"`
}

// Relocation is one format relocation entry.
type Relocation struct {
	ID      int64  `json:"id"`
	Address uint64 `json:"address"`
	Value   uint64 `json:"value"`
	Symbol  string `json:"symbol,omitempty"`
}

// Page is one keyset-paginated query result. NextCursor is empty at the end.
// The cursor is opaque to callers and survives concurrent inserts.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
	Limit      int    `json:"limit"`
}

// SymbolQuery filters ListSymbols. Zero values mean "no filter".
type SymbolQuery struct {
	Limit        int
	Cursor       string
	Name         string // exact name or mangled name
	NameContains string
	Kind         string // function | object | unknown
	Imported     *bool
	MinAddress   uint64
	MaxAddress   uint64
}

// FunctionQuery filters ListFunctions.
type FunctionQuery struct {
	Limit        int
	Cursor       string
	Name         string
	NameContains string
	MinAddress   uint64
	MaxAddress   uint64
}

// ProjectSummary is one row of Store.List.
type ProjectSummary struct {
	ProjectID     string     `json:"project_id"`
	Binary        BinaryInfo `json:"binary"`
	DatabasePath  string     `json:"database_path"`
	DatabaseBytes int64      `json:"database_bytes"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Stats reports stored volumes and materialisation counts. The per-layer byte
// values are the logical payload sizes; DatabaseBytes is the on-disk file plus
// its WAL.
type Stats struct {
	ProjectID            string `json:"project_id"`
	DatabasePath         string `json:"database_path"`
	DatabaseBytes        int64  `json:"database_bytes"`
	SourceBytes          int64  `json:"source_bytes"`
	SchemaVersion        int    `json:"schema_version"`
	AnalyzerVersion      string `json:"analyzer_version"`
	LoaderVersion        string `json:"loader_version"`
	Sections             int64  `json:"sections"`
	Symbols              int64  `json:"symbols"`
	Functions            int64  `json:"functions"`
	Relocations          int64  `json:"relocations"`
	AssemblyArtifacts    int64  `json:"assembly_artifacts"`
	AssemblyBytes        int64  `json:"assembly_bytes"`
	AssemblyInstructions int64  `json:"assembly_instructions"`
	LowIRArtifacts       int64  `json:"lowir_artifacts"`
	LowIRInstructions    int64  `json:"lowir_instructions"`
	LowIRBlocks          int64  `json:"lowir_blocks"`
	LowIRBytes           int64  `json:"lowir_bytes"`
	MemoryAccesses       int64  `json:"memory_accesses"`
	Calls                int64  `json:"calls"`
	SourceViews          int64  `json:"source_views"`
	SourceViewBytes      int64  `json:"source_view_bytes"`
	PayloadBlobs         int64  `json:"payload_blobs"`
	PayloadChunks        int64  `json:"payload_chunks"`
	PayloadBytes         int64  `json:"payload_bytes"`
	ImportMillis         int64  `json:"import_millis"`
}

// AddressMapping is the answer to "what is at this address": the containing
// section, file offset, function, and instruction when a layer is materialised.
type AddressMapping struct {
	Address          uint64            `json:"address"`
	Section          *Section          `json:"section,omitempty"`
	FileOffset       *uint64           `json:"file_offset,omitempty"`
	Function         *Function         `json:"function,omitempty"`
	Instruction      *InstructionLine  `json:"instruction,omitempty"`
	LowIRInstruction *LowIRInstruction `json:"lowir_instruction,omitempty"`
}
