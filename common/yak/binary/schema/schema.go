// Package schema defines the single JSON envelope every reify entry point
// returns. The CLI, the MCP server and the skill all read this shape, so a
// caller never has to switch on which backend produced the answer.
package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Version is the envelope version. A breaking field change increments it.
const Version = 1

// Backend names identify the implementation behind an answer.
const (
	BackendYaklangReify = "yaklang.reify"
	BackendJavaJive     = "javajive"
	BackendDotNet       = "reify.dotnet"
)

// Kinds classify the input.
const (
	KindNative    = "native"
	KindJava      = "java"
	KindDotNet    = "dotnet"
	KindArchive   = "archive"
	KindDirectory = "directory"
	KindUnknown   = "unknown"
)

// Error codes are stable strings a caller may switch on. The CLI exit code
// mapping lives in internal/cli.
const (
	CodeUsage            = "usage_error"
	CodeInputNotFound    = "input_not_found"
	CodeUnsupportedInput = "unsupported_input"
	CodeBackendFailed    = "backend_failed"
	CodeTimeout          = "timeout"
	CodeClassNotFound    = "class_not_found"
	CodeInternal         = "internal_error"
	CodeAddrUnmapped     = "E_ADDR_UNMAPPED"
	CodeAddrOutOfRange   = "E_ADDR_OUT_OF_RANGE"
	// CodeSourceMapUnavailable means byte-level traceability cannot answer
	// because no sourcemap is recorded for the function. The error message
	// names the reason; it is never an empty answer.
	CodeSourceMapUnavailable = "sourcemap_unavailable"
)

// Report is the unified answer. Exactly one command fills the relevant
// sections; the metadata fields are shared by every command.
type Report struct {
	SchemaVersion int    `json:"schema_version"`
	OK            bool   `json:"ok"`
	Command       string `json:"command"`
	Backend       string `json:"backend,omitempty"`
	Detail        string `json:"detail,omitempty"`
	// Partial reports that a budget, a truncated decode or an unresolved
	// decision limited the answer. Diagnostics say why.
	Partial bool `json:"partial,omitempty"`
	// Packed reports that an executable section looks packed or encrypted, so
	// lifted code from it may be meaningless. Detect sets it.
	Packed bool `json:"packed,omitempty"`

	Input Input  `json:"input"`
	Kind  string `json:"kind"`
	// Format is the container format: elf, pe, macho, coff, archive, mz, jar,
	// class, directory or unknown.
	Format string `json:"format"`
	Arch   string `json:"arch,omitempty"`
	Bits   int    `json:"bits,omitempty"`
	OS     string `json:"os,omitempty"`
	// ByteOrder is little or big.
	ByteOrder string `json:"byte_order,omitempty"`
	// Address is the queried address for explain. It is omitted elsewhere.
	Address  uint64 `json:"address,omitempty"`
	Language string `json:"language,omitempty"`
	Runtime  string `json:"runtime,omitempty"`
	Compiler string `json:"compiler,omitempty"`

	Symbols   []Symbol   `json:"symbols"`
	Functions []Function `json:"functions"`
	// Function and Section are the singular containing records Explain fills.
	// Functions and Sections keep the full lists; these aliases save a caller
	// from indexing a one-element list and make a null answer explicit.
	Function *Function `json:"function,omitempty"`
	Section  *Section  `json:"section,omitempty"`
	// RelatedFunctions lists callers, callees or class methods without parsing
	// their bodies.
	RelatedFunctions []RelatedFunction `json:"related_functions"`
	Structs          []Struct          `json:"structs"`
	Stack            []StackVar        `json:"stack"`
	Sections         []Section         `json:"sections"`
	Xrefs            []Xref            `json:"xrefs"`
	Coverage         *Coverage         `json:"coverage,omitempty"`
	Constants        []Constant        `json:"constants"`
	Relocations      []Relocation      `json:"relocations"`
	Dynamic          *DynamicInfo      `json:"dynamic,omitempty"`
	Imports          []ImportRecord    `json:"imports"`
	// Reachability joins imports to decoded call sites when dynamic runs with
	// --reachability. BoundaryIssues carries functions --check-boundary issues.
	Reachability   []ImportReachability `json:"reachability"`
	BoundaryIssues []BoundaryIssue      `json:"boundary_issues"`
	Strings        []StringRecord       `json:"strings"`
	Dump           *DumpResult          `json:"dump,omitempty"`
	Line           *LineInfo            `json:"line,omitempty"`
	// ConstantError carries the stable engine code when a constant search
	// fails. Report.Error stays the command-level usage/backend code.
	ConstantError *ExtractError `json:"constant_error,omitempty"`
	// ConstantGroup is the value group id when every match carries one value.
	// ConstantGroupCount is the number of distinct matched values.
	ConstantGroup      string `json:"constant_group,omitempty"`
	ConstantGroupCount int    `json:"constant_group_count,omitempty"`

	// Incomplete lists functions that could not be decoded in a multi-function
	// request. The rest of the answer stays valid.
	Incomplete []Incomplete `json:"incomplete"`

	// DataFiles lists the data blobs a --data external source render wrote
	// beside the saved report. Bytes are never encoded; the CLI writes them to
	// Path first.
	DataFiles []DataFile `json:"data_files"`

	// CallTargets maps a text address to the recovered function name that owns
	// it. It lets renderers name internal call targets that fall outside the
	// paginated Functions list.
	CallTargets map[string]string `json:"call_targets,omitempty"`

	// Extract is the typed data extraction result. Extracts carries every
	// requested address when the caller supplies a batch.
	Extract  *ExtractedData  `json:"extract,omitempty"`
	Extracts []ExtractedData `json:"extracts"`

	// Disassembly, LowIR, SSAIR and Source carry rendered text. A mode fills
	// only the layer it was asked for.
	Disassembly string `json:"disassembly,omitempty"`
	LowIR       string `json:"lowir,omitempty"`
	SSAIR       string `json:"ssair,omitempty"`
	Source      string `json:"source,omitempty"`
	// SourceMap is the line-to-instruction map attached by --sourcemap.
	SourceMap *SourceMapInfo `json:"sourcemap,omitempty"`
	// Trace is the byte-level trace of one address or one source line.
	Trace *TraceInfo `json:"trace,omitempty"`

	Java *JavaResult `json:"java,omitempty"`

	// Entry and ELFHeader expose header facts Detect would otherwise force a
	// caller to recover from sections and arithmetic.
	Entry      *EntryInfo `json:"entry,omitempty"`
	EntryPoint uint64     `json:"entry_point,omitempty"`
	ELFHeader  *ELFHeader `json:"elf_header,omitempty"`
	// ELF detect facts. No SHT_SYMTAB means stripped, even with SHT_DYNSYM.
	// An empty interpreter means no PT_INTERP; nil means not determined.
	Stripped    *bool   `json:"stripped,omitempty"`
	Interpreter *string `json:"interpreter,omitempty"`

	// BuildID, Debuglink and Comment are ELF build facts. They let a caller
	// locate a matching external debuginfo file without readelf.
	BuildID   string         `json:"build_id,omitempty"`
	Debuglink *DebuglinkInfo `json:"debuglink,omitempty"`
	// PDBPath is the CodeView PDB path from a PE debug directory.
	PDBPath string `json:"pdb_path,omitempty"`
	// IAT is the import address table range, from directory 12 or from the
	// import descriptors when the directory is empty.
	IAT     *IATInfo `json:"iat,omitempty"`
	Comment string   `json:"comment,omitempty"`
	// EntryReport is the entry-to-main chain. It is filled by the entry
	// command; Entry keeps the plain header fact used by detect.
	EntryReport *EntryReport `json:"entry_report,omitempty"`
	// ProgramHeaders is the ELF program-header table.
	ProgramHeaders []ProgramHeader `json:"program_headers"`
	// FDEs is the raw .eh_frame list. HasFDE marks a recovered function whose
	// start has one, so an FDE count and a symbol count can be compared.
	FDEs  []FDE      `json:"fdes"`
	Calls []CallEdge `json:"calls"`
	// Count is the number of matches for a count-mode query. CountOnly makes
	// renderers print just that number.
	Count     int  `json:"count,omitempty"`
	CountOnly bool `json:"count_only,omitempty"`
	// ResolveTargets asks the text renderer to append target=0x... to every
	// instruction that has one.
	ResolveTargets bool `json:"resolve_targets,omitempty"`

	// Verification is the cross-path consistency result for one address.
	Verification *Verification `json:"verification,omitempty"`
	// Table is a structured array decode.
	Table *TableResult `json:"table,omitempty"`
	// Cache reports whether this answer came from the durable cache. A nil
	// value means the command ran with --no-cache or has no cache key.
	Cache *CacheInfo `json:"cache,omitempty"`
	// Project carries the durable project store answer. The store owns the
	// shape; the CLI and MCP surface it unchanged.
	Project map[string]any `json:"project,omitempty"`
	// Projects is the project list. It is a top-level list so filter, sort and
	// paging apply like any other primary list.
	Projects []map[string]any `json:"projects,omitempty"`
	// Results holds one item per batch request. Each item embeds the report
	// the single command would have produced.
	Results []BatchItem `json:"results,omitempty"`
	// JumpTables are recovered switch dispatch tables.
	JumpTables []JumpTable `json:"jump_tables"`

	// Instructions is the structured form of Disassembly. Address, bytes and
	// text are always present; Target is filled for direct control flow.
	Instructions []Instruction `json:"instructions"`

	Diagnostics []Diagnostic `json:"diagnostics"`
	Stats       *Stats       `json:"stats"`
	Truncated   []string     `json:"truncated"`
	Error       *Error       `json:"error,omitempty"`
}

// Input identifies the bytes an answer describes.
type Input struct {
	Path    string `json:"path"`
	AbsPath string `json:"abs_path,omitempty"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256,omitempty"`
	// Fingerprint is a cheap identity: size, modification time and the first
	// 64 KiB. It changes when the file is rebuilt and costs one small read,
	// while SHA256 needs a full pass over a 273 MB image.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// DescribeOptions selects how much of the input DescribeInputWith reads. The
// zero value is the lite profile: a stat plus a 64 KiB head fingerprint.
type DescribeOptions struct {
	// FullSHA256 hashes the whole file (up to 512 MiB).
	FullSHA256 bool
}

// Symbol is one named address.
type Symbol struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Mangled   string `json:"mangled,omitempty"`
	Demangled string `json:"demangled,omitempty"`
	Address   uint64 `json:"address"`
	Size      uint64 `json:"size,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Imported  bool   `json:"imported,omitempty"`
	Dynamic   bool   `json:"dynamic,omitempty"`
	Library   string `json:"library,omitempty"`
	Source    string `json:"source,omitempty"`
}

// Function is one recovered code unit. Source names the discovery channel:
// symbol, eh_frame, function_start, init_array, plt, entry, call_target or
// scan. Trusted is true only for metadata-backed starts.
type Function struct {
	ID              string `json:"id,omitempty"`
	Name            string `json:"name"`
	Address         uint64 `json:"address"`
	Size            uint64 `json:"size,omitempty"`
	Source          string `json:"source,omitempty"`
	Trusted         bool   `json:"trusted"`
	Confidence      string `json:"confidence,omitempty"`
	HasFDE          bool   `json:"has_fde,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Extended        bool   `json:"extended,omitempty"`
	ExtensionCapped bool   `json:"extension_capped,omitempty"`
	OriginalSize    uint64 `json:"original_size,omitempty"`
}

// Section is one image section. Flags is a stable list of section-permission
// names (write, alloc, exec, ...); FlagsRaw keeps the loader's numeric value.
// Executable comes from the loader's executable ranges, not from
// format-specific flags. FileBacked is false for a zero-fill section.
type Section struct {
	Name           string `json:"name"`
	VirtualAddress uint64 `json:"vaddr"`
	FileOffset     uint64 `json:"offset"`
	// Address and OffsetAlias repeat vaddr and offset under the names every
	// other command uses, so one jq expression reads any report. The original
	// keys stay for callers that already depend on them.
	Address     uint64 `json:"address"`
	OffsetAlias uint64 `json:"file_offset"`
	FileSize    uint64 `json:"file_size"`
	// Size is the section's declared size (ELF sh_size), the number readelf
	// prints. It equals MemorySize and stays nonzero for .bss, where FileSize
	// is 0 because the section has no file-backed bytes.
	Size       uint64   `json:"size"`
	MemorySize uint64   `json:"memory_size"`
	Flags      []string `json:"flags"`
	FlagsRaw   uint64   `json:"flags_raw"`
	Type       uint32   `json:"type,omitempty"`
	TypeName   string   `json:"type_name,omitempty"`
	EntSize    uint64   `json:"entsize,omitempty"`
	Link       uint32   `json:"link,omitempty"`
	Info       uint32   `json:"info,omitempty"`
	Executable bool     `json:"executable"`
	Writable   bool     `json:"writable"`
	FileBacked bool     `json:"file_backed"`
	// Entropy is the Shannon entropy of a sampled prefix, 0 to 8. Detect
	// fills it; a packed or encrypted section sits above 7.2.
	Entropy float64 `json:"entropy,omitempty"`
}

// Xref is one direct reference to the requested address.
type Xref struct {
	// From is the compatibility spelling. FromAddress is the canonical field;
	// both carry the same value in an emitted report.
	From           uint64 `json:"from"`
	FromAddress    uint64 `json:"from_address"`
	To             uint64 `json:"to"`
	Kind           string `json:"kind"`
	RefType        string `json:"ref_type,omitempty"`
	Instruction    string `json:"instruction,omitempty"`
	Bytes          string `json:"bytes,omitempty"`
	Size           int    `json:"size,omitempty"`
	Section        string `json:"section,omitempty"`
	Function       uint64 `json:"function,omitempty"`
	FunctionName   string `json:"function_name,omitempty"`
	BoundarySource string `json:"boundary_source,omitempty"`
	Confidence     string `json:"confidence"`
	// Container describes the storage that owns the target address. A data
	// pointer has no function owner, so this field carries section and symbol
	// context instead of leaving function_name empty with no explanation.
	Container *XrefContainer `json:"container,omitempty"`
	// TargetValue is the decoded string or constant at To when --with-values
	// was requested.
	TargetValue string `json:"target_value,omitempty"`
	TargetKind  string `json:"target_kind,omitempty"`
	// Note explains a data-pointer hit that has no direct code owner.
	Note string `json:"note,omitempty"`
}

// XrefContainer is the owning storage for one xref target.
type XrefContainer struct {
	Kind    string `json:"kind"`
	Address uint64 `json:"address"`
	Name    string `json:"name,omitempty"`
	Section string `json:"section,omitempty"`
}

// Relocation is one loader-written fix.
type Relocation struct {
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset,omitempty"`
	Type       string `json:"type,omitempty"`
	Symbol     string `json:"symbol,omitempty"`
	Value      uint64 `json:"value,omitempty"`
	Section    string `json:"section,omitempty"`
}

// ImportRecord is one dynamically imported symbol and its optional PLT stub
// and GOT slot. Address is the loader-recorded definition: an ELF import names
// its GOT slot, and a format without relocations may leave it zero.
type ImportRecord struct {
	Name    string `json:"name"`
	Library string `json:"library,omitempty"`
	// Module is the same value as Library. PE calls the owning image a
	// module; ELF and Mach-O call it a library. Both names are emitted so an
	// operator can use --fields module without a per-format table.
	Module   string `json:"module,omitempty"`
	Address  uint64 `json:"address,omitempty"`
	PLT      uint64 `json:"plt,omitempty"`
	PLTName  string `json:"plt_name,omitempty"`
	GOT      uint64 `json:"got,omitempty"`
	Resolved bool   `json:"resolved"`
}

// ImportReachability reports whether an import is called and from where.
// Unreachable entries stay in the list: an unused import is evidence.
type ImportReachability struct {
	Name       string `json:"name"`
	Library    string `json:"library,omitempty"`
	Address    uint64 `json:"address,omitempty"`
	PLT        uint64 `json:"plt,omitempty"`
	Reachable  bool   `json:"reachable"`
	Caller     uint64 `json:"caller,omitempty"`
	CallerName string `json:"caller_name,omitempty"`
	Site       uint64 `json:"site,omitempty"`
	CallSites  int    `json:"call_sites,omitempty"`
	Indirect   bool   `json:"indirect,omitempty"`
	Slot       uint64 `json:"slot,omitempty"`
}

// BoundaryIssue is one reason a recovered boundary list cannot be trusted.
type BoundaryIssue struct {
	Kind          string `json:"kind"`
	Address       uint64 `json:"address"`
	Name          string `json:"name,omitempty"`
	Size          uint64 `json:"size"`
	Source        string `json:"source,omitempty"`
	Confidence    string `json:"confidence,omitempty"`
	ConflictsWith uint64 `json:"conflicts_with,omitempty"`
}

// DynamicInfo is the dynamic dependency and symbol surface.
type DynamicInfo struct {
	Libraries []string `json:"libraries"`
	Symbols   []Symbol `json:"symbols"`
}

// StringRecord is one printable run extracted from a section.
type StringRecord struct {
	// Address is absent for a run in a non-allocated section. Such a run has a
	// file offset, not a virtual address.
	Address       *uint64 `json:"address,omitempty"`
	SectionOffset uint64  `json:"section_offset"`
	Source        string  `json:"source,omitempty"`
	Confidence    string  `json:"confidence,omitempty"`
	FileOffset    uint64  `json:"file_offset"`
	Section       string  `json:"section"`
	Length        uint64  `json:"length"`
	// Size repeats Length under the name every other command uses.
	Size     uint64      `json:"size"`
	Encoding string      `json:"encoding"`
	Value    string      `json:"value"`
	UsedBy   []StringRef `json:"used_by,omitempty"`
}

type StringRef struct {
	From         uint64 `json:"from"`
	Function     uint64 `json:"function,omitempty"`
	FunctionName string `json:"function_name,omitempty"`
	Instruction  string `json:"instruction,omitempty"`
	Kind         string `json:"kind,omitempty"`
}

// DumpLine is one hex row.
type DumpLine struct {
	Address uint64 `json:"address"`
	Hex     string `json:"hex"`
	ASCII   string `json:"ascii"`
}

// DumpResult is one section or address range dump.
type DumpResult struct {
	Address    uint64     `json:"address"`
	FileOffset uint64     `json:"file_offset"`
	Section    string     `json:"section,omitempty"`
	Size       uint64     `json:"size"`
	Lines      []DumpLine `json:"lines"`
}

// SourceMapInfo is the pseudo-source line-to-instruction map of one function.
// Available=false means no map could be produced; Reason names why and is never
// left empty in that case.
type SourceMapInfo struct {
	Available bool             `json:"available"`
	Reason    string           `json:"reason,omitempty"`
	Function  *SourceMapSymbol `json:"function,omitempty"`
	Lines     []SourceMapLine  `json:"lines"`
}

// SourceMapSymbol names the function a sourcemap describes.
type SourceMapSymbol struct {
	Name    string `json:"name"`
	Address uint64 `json:"address"`
}

// SourceMapLine is one pseudo-source line and the machine instructions that
// produced it.
type SourceMapLine struct {
	Line         int                 `json:"line"`
	Text         string              `json:"text"`
	Instructions []SourceInstruction `json:"instructions"`
}

// SourceInstruction is one machine instruction behind a source line or a trace.
// Bytes is the raw instruction encoding as space-separated lowercase hex.
type SourceInstruction struct {
	ID         string `json:"id,omitempty"`
	Address    uint64 `json:"address"`
	Size       uint64 `json:"size"`
	FileOffset uint64 `json:"file_offset,omitempty"`
	Bytes      string `json:"bytes,omitempty"`
	Section    string `json:"section,omitempty"`
}

// TraceInfo answers one address or one source line. The address form fills
// Address, Size, FileOffset, Bytes, Text, Function and Section; the line form
// fills Line, SourceText, Function and Instructions.
type TraceInfo struct {
	Address       uint64              `json:"address,omitempty"`
	Size          uint64              `json:"size,omitempty"`
	FileOffset    uint64              `json:"file_offset,omitempty"`
	Bytes         string              `json:"bytes,omitempty"`
	Text          string              `json:"text,omitempty"`
	InstructionID string              `json:"instruction_id,omitempty"`
	Function      *TraceFunction      `json:"function,omitempty"`
	Section       *TraceSectionInfo   `json:"section,omitempty"`
	Line          int                 `json:"line,omitempty"`
	SourceText    string              `json:"source_text,omitempty"`
	Instructions  []SourceInstruction `json:"instructions,omitempty"`
}

// TraceFunction names the function that owns a traced address.
type TraceFunction struct {
	Name    string `json:"name"`
	Address uint64 `json:"address"`
	Size    uint64 `json:"size,omitempty"`
	Source  string `json:"source,omitempty"`
}

// TraceSectionInfo names the section that contains a traced address.
type TraceSectionInfo struct {
	Name       string `json:"name"`
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset"`
	Size       uint64 `json:"size"`
	Executable bool   `json:"executable"`
}

// CacheInfo describes one cache decision. Hit=true means the answer was read
// from the store; the command did not parse the binary. Reason explains a miss:
// no_cache, versions_changed, options_changed, refresh or cache_disabled. A
// report without a version sidecar counts as versions_changed, never as a hit.
type CacheInfo struct {
	Hit             bool   `json:"hit"`
	Reason          string `json:"reason,omitempty"`
	Key             string `json:"key,omitempty"`
	ProjectID       string `json:"project_id,omitempty"`
	ReportPath      string `json:"report_path,omitempty"`
	AnalyzerVersion string `json:"analyzer_version,omitempty"`
	LoaderVersion   string `json:"loader_version,omitempty"`
	Invalidated     bool   `json:"invalidated,omitempty"`
}

// BatchItem is one request result. Report is the exact envelope the command
// produces on its own, so a batch caller reads the same fields.
type BatchItem struct {
	ID       string         `json:"id"`
	OK       bool           `json:"ok"`
	ExitCode int            `json:"exit_code"`
	Command  string         `json:"command,omitempty"`
	Report   map[string]any `json:"report,omitempty"`
	Error    string         `json:"error,omitempty"`
	Skipped  bool           `json:"skipped,omitempty"`
}

// LineInfo is one addr2line answer.
type LineInfo struct {
	Address     uint64        `json:"address"`
	Found       bool          `json:"found"`
	File        string        `json:"file,omitempty"`
	Line        int           `json:"line,omitempty"`
	Function    string        `json:"function,omitempty"`
	InlineStack []InlineFrame `json:"inline_stack,omitempty"`
	Reason      string        `json:"reason,omitempty"`
}

type Verification struct {
	Address uint64 `json:"address"`
	// OK covers the required checks only. A missing DWARF line table is
	// optional, so its absence reports Status degraded instead of failing.
	OK     bool          `json:"ok"`
	Status string        `json:"status"`
	Checks []VerifyCheck `json:"checks"`
}

type TableResult struct {
	Address        uint64           `json:"address"`
	Stride         uint64           `json:"stride"`
	Count          int              `json:"count"`
	RequestedCount int              `json:"requested_count,omitempty"`
	RowsScanned    int              `json:"rows_scanned,omitempty"`
	AvailableBytes uint64           `json:"available_bytes,omitempty"`
	Fields         []TableField     `json:"fields"`
	Rows           []map[string]any `json:"rows"`
	Resolved       int              `json:"resolved_relocations,omitempty"`
	Truncated      bool             `json:"truncated"`
	// Terminated is true when an all-zero row ended the scan before --count.
	Terminated bool             `json:"terminated"`
	Terminator *TableTerminator `json:"terminator,omitempty"`
}

// TableTerminator names the all-zero row that stopped a table scan.
type TableTerminator struct {
	Row     int    `json:"row"`
	Address uint64 `json:"address"`
}

type JumpTable struct {
	Site         uint64   `json:"site"`
	TableAddress uint64   `json:"table_address"`
	EntrySize    int      `json:"entry_size"`
	Count        int      `json:"count"`
	Targets      []uint64 `json:"targets,omitempty"`
	Resolved     bool     `json:"resolved"`
	Note         string   `json:"note,omitempty"`
}

type TableField struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Offset uint64 `json:"offset"`
	Size   uint64 `json:"size,omitempty"`
}

type VerifyCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	// Status is ok, failed or skipped. Required marks a check whose failure
	// fails Verification.OK.
	Status   string `json:"status"`
	Required bool   `json:"required"`
	Detail   string `json:"detail,omitempty"`
}

type InlineFrame struct {
	Function string `json:"function,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Depth    int    `json:"depth,omitempty"`
}

// RelatedFunction is a caller, callee or class method reported beside a
// focused lift. It is metadata: the function body was not parsed.
type RelatedFunction struct {
	Address  uint64 `json:"address"`
	Name     string `json:"name"`
	Relation string `json:"relation"`
}

// Constant is one searched value and its provenance.
type Constant struct {
	Address       uint64 `json:"address"`
	Source        string `json:"source,omitempty"`
	Confidence    string `json:"confidence,omitempty"`
	FileOffset    uint64 `json:"file_offset"`
	Section       string `json:"section,omitempty"`
	Kind          string `json:"kind"`
	SectionOffset uint64 `json:"section_offset"`
	Size          uint64 `json:"size"`
	// MatchOffset is the substring offset inside the containing C string.
	MatchOffset uint64 `json:"match_offset,omitempty"`
	Preview     string `json:"preview,omitempty"`
	// Value repeats Preview as one field for jq reuse across strings, constants
	// and extract. It is the formatted preview, not a decoded number.
	Value          string `json:"value,omitempty"`
	RawHex         string `json:"raw_hex,omitempty"`
	RawBytes       uint64 `json:"raw_bytes,omitempty"`
	RawTruncated   bool   `json:"raw_truncated,omitempty"`
	SameValueGroup string `json:"same_value_group,omitempty"`
	SameValueCount int    `json:"same_value_count,omitempty"`
	// Context is the --around window; nil when the caller did not ask.
	Context *ExtractContext `json:"context,omitempty"`
	// Refs are direct references when --with-refs was requested.
	Refs []ConstantRef `json:"refs,omitempty"`
}

type ConstantRef struct {
	From         uint64 `json:"from"`
	Function     uint64 `json:"function,omitempty"`
	FunctionName string `json:"function_name,omitempty"`
	Instruction  string `json:"instruction,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Confidence   string `json:"confidence,omitempty"`
}

// ExtractedData is one value decoded from a file address.
type ExtractedData struct {
	Address         uint64          `json:"address"`
	FileOffset      uint64          `json:"file_offset"`
	Kind            string          `json:"kind"`
	Size            uint64          `json:"size"`
	Truncated       bool            `json:"truncated"`
	Section         string          `json:"section,omitempty"`
	SectionOffset   uint64          `json:"section_offset"`
	Source          string          `json:"source,omitempty"`
	Encoding        string          `json:"encoding,omitempty"`
	RawBytes        []byte          `json:"raw_bytes,omitempty"`
	StringValue     string          `json:"string_value,omitempty"`
	UintValue       *uint64         `json:"uint_value,omitempty"`
	IntValue        *int64          `json:"int_value,omitempty"`
	FloatValue      *float64        `json:"float_value,omitempty"`
	PointerValue    *uint64         `json:"pointer_value,omitempty"`
	ResolvedAddress uint64          `json:"resolved_address,omitempty"`
	Confidence      string          `json:"confidence,omitempty"`
	Context         *ExtractContext `json:"context,omitempty"`
	Error           *ExtractError   `json:"error,omitempty"`

	// Value mirrors the decoded value in one field. A caller reads it without
	// probing string_value, uint_value, int_value, float_value and
	// pointer_value in turn. The typed fields stay for exact typing.
	Value any `json:"value,omitempty"`
}

// ExtractError is one extraction failure.
type ExtractError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DataFile is one external data blob.
type DataFile struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Base    uint64 `json:"base"`
	Size    uint64 `json:"size"`
	Section string `json:"section,omitempty"`
	Bytes   []byte `json:"-"`
}

// Incomplete is one function a batch decode could not handle.
type Incomplete struct {
	Address uint64 `json:"address"`
	Name    string `json:"name,omitempty"`
	Error   string `json:"error"`
}

// Struct mirrors core/structrecover.Struct. The JSON field names match the
// yaklang `reify lift --json` output so a caller can diff the two directly.
type Struct struct {
	ID      string  `json:"id,omitempty"`
	Name    string  `json:"name,omitempty"`
	Size    int64   `json:"size"`
	Fields  []Field `json:"fields"`
	Members []int64 `json:"members,omitempty"`
	// Functions names the recovered functions whose accesses produced this
	// layout. It is the reverse lookup for the otherwise internal member ids.
	Functions    []string `json:"functions,omitempty"`
	Hits         int      `json:"hits"`
	Conflicts    int      `json:"conflicts,omitempty"`
	Score        float64  `json:"score,omitempty"`
	Confidence   float64  `json:"confidence"`
	Union        bool     `json:"union,omitempty"`
	UnionMembers []Field  `json:"union_members,omitempty"`
	Recursive    bool     `json:"recursive,omitempty"`
	Stack        bool     `json:"stack"`
	Interior     bool     `json:"interior,omitempty"`
	FixedBase    bool     `json:"fixed_base,omitempty"`
	Flavor       string   `json:"flavor,omitempty"`
}

// Field mirrors core/structrecover.Field.
type Field struct {
	Offset          int64   `json:"offset"`
	Size            int64   `json:"size"`
	Kind            string  `json:"kind"`
	Name            string  `json:"name,omitempty"`
	Stride          int64   `json:"stride,omitempty"`
	Count           int64   `json:"count,omitempty"`
	PointerTo       int64   `json:"pointer_to,omitempty"`
	CharPointer     bool    `json:"char_pointer,omitempty"`
	Char            bool    `json:"char,omitempty"`
	PointerDepth    int     `json:"pointer_depth,omitempty"`
	Pointee         string  `json:"pointee,omitempty"`
	Unsigned        bool    `json:"unsigned,omitempty"`
	FunctionPointer bool    `json:"function_pointer,omitempty"`
	Nested          *Struct `json:"nested,omitempty"`
	Read            bool    `json:"read,omitempty"`
	Write           bool    `json:"write,omitempty"`
	Hits            int     `json:"hits"`
	Confidence      float64 `json:"confidence"`
}

// StackVar mirrors core/structrecover.StackVar.
type StackVar struct {
	ID        string  `json:"id,omitempty"`
	FuncID    int64   `json:"func_id"`
	Offset    int64   `json:"offset"`
	Size      int64   `json:"size"`
	Aggregate bool    `json:"aggregate,omitempty"`
	Fields    []Field `json:"fields,omitempty"`
	Object    int64   `json:"object,omitempty"`
	Flavor    string  `json:"flavor,omitempty"`
}

// JavaResult is the javajive answer.
type JavaResult struct {
	Classes      []JavaClass `json:"classes"`
	TotalClasses int         `json:"total_classes"`
	Source       string      `json:"source,omitempty"`
	SourceClass  string      `json:"source_class,omitempty"`
}

// JavaClass is one parsed .class file.
type JavaClass struct {
	ID           string       `json:"id,omitempty"`
	Name         string       `json:"name"`
	InternalName string       `json:"internal_name,omitempty"`
	Super        string       `json:"super,omitempty"`
	Interfaces   []string     `json:"interfaces,omitempty"`
	AccessFlags  []string     `json:"access_flags,omitempty"`
	Major        int          `json:"major_version,omitempty"`
	Minor        int          `json:"minor_version,omitempty"`
	Fields       []JavaMember `json:"fields,omitempty"`
	Methods      []JavaMember `json:"methods,omitempty"`
	FieldCount   int          `json:"field_count"`
	MethodCount  int          `json:"method_count"`
	SourceFile   string       `json:"source_file,omitempty"`
}

// JavaMember is a field or method of a Java class.
type JavaMember struct {
	Name        string   `json:"name"`
	Descriptor  string   `json:"descriptor,omitempty"`
	Type        string   `json:"type,omitempty"`
	AccessFlags []string `json:"access_flags,omitempty"`
}

// Diagnostic is one non-fatal finding.
type Diagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message"`
}

// Stats records counts and timing.
type Stats struct {
	SymbolsTotal        int   `json:"symbols_total"`
	SymbolsReturned     int   `json:"symbols_returned"`
	FunctionsTotal      int   `json:"functions_total"`
	FunctionsReturned   int   `json:"functions_returned"`
	StructsTotal        int   `json:"structs_total"`
	ClassesTotal        int   `json:"classes_total"`
	Instructions        int   `json:"instructions"`
	LowIRFunctions      int   `json:"lowir_functions"`
	LowIRBlocks         int   `json:"lowir_blocks"`
	LowIRValues         int   `json:"lowir_values"`
	Sections            int   `json:"sections"`
	XrefsTotal          int   `json:"xrefs_total"`
	ConstantsTotal      int   `json:"constants_total"`
	RelocationsTotal    int   `json:"relocations_total"`
	StringsTotal        int   `json:"strings_total"`
	DynamicSymbols      int   `json:"dynamic_symbols_total"`
	ImportsTotal        int   `json:"imports_total"`
	ConstantGroups      int   `json:"constant_groups"`
	Returned            int   `json:"returned"`
	Total               int   `json:"total"`
	Limit               int   `json:"limit"`
	ElapsedMS           int64 `json:"elapsed_ms"`
	LiftMS              int64 `json:"lift_ms"`
	RecoverMS           int64 `json:"recover_ms"`
	TruncatedSymbols    int   `json:"truncated_symbols"`
	TruncatedFunctions  int   `json:"truncated_functions"`
	SectionsOmitted     int   `json:"sections_omitted,omitempty"`
	FDETotal            int   `json:"fde_total"`
	CallsTotal          int   `json:"calls_total"`
	ReachabilityTotal   int   `json:"reachability_total"`
	BoundaryIssuesTotal int   `json:"boundary_issues_total"`
	// OutputBytes is the compact JSON payload size measured by the CLI before
	// the final pretty encoding. Clipped is true when any list was reduced by
	// a limit or by --summary.
	OutputBytes int64 `json:"output_bytes"`
	Clipped     bool  `json:"clipped"`
	// ProjectsTotal and ProjectBytes describe the store for `project list`.
	// ProjectsTotal counts binaries, including the ones only the report cache
	// knows. ReportEntries and ReportBytes cover the cached reports alone.
	ProjectsTotal int   `json:"projects_total"`
	ProjectBytes  int64 `json:"project_bytes"`
	ReportEntries int   `json:"report_entries"`
	ReportBytes   int64 `json:"report_bytes"`
	// BatchOK, BatchFailed and BatchSkipped count batch items. Failed
	// excludes skipped items.
	BatchOK      int            `json:"batch_ok"`
	BatchFailed  int            `json:"batch_failed"`
	BatchSkipped int            `json:"batch_skipped"`
	Boundaries   *BoundaryStats `json:"boundaries,omitempty"`
}

// BoundaryStats mirrors core.BoundaryStats so a caller can see which channel
// produced each function.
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
}

// EntryInfo is where the loader starts execution.
type EntryInfo struct {
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset,omitempty"`
	Section    string `json:"section,omitempty"`
	Source     string `json:"source,omitempty"`
}

// ELFHeader carries the e_* fields callers otherwise read from the first 64
// bytes. It is present only for ELF inputs.
type ELFHeader struct {
	Class     string `json:"class"`
	Data      string `json:"data"`
	Type      string `json:"type"`
	Machine   string `json:"machine"`
	Entry     uint64 `json:"e_entry"`
	PHOff     uint64 `json:"e_phoff"`
	SHOff     uint64 `json:"e_shoff"`
	Flags     uint64 `json:"e_flags"`
	EHSize    uint64 `json:"e_ehsize"`
	PHEntSize uint64 `json:"e_phentsize"`
	PHNum     uint64 `json:"e_phnum"`
	SHEntSize uint64 `json:"e_shentsize"`
	SHNum     uint64 `json:"e_shnum"`
	SHStrNdx  uint64 `json:"e_shstrndx"`
}

// Instruction is one decoded assembly line.
type Instruction struct {
	Address       uint64   `json:"address"`
	Function      uint64   `json:"function,omitempty"`
	FunctionName  string   `json:"function_name,omitempty"`
	FileOffset    uint64   `json:"file_offset,omitempty"`
	Bytes         string   `json:"bytes"`
	Text          string   `json:"text"`
	Target        string   `json:"target,omitempty"`
	TargetAddress uint64   `json:"target_address,omitempty"`
	TargetKind    string   `json:"target_kind,omitempty"`
	Annotations   []string `json:"annotations,omitempty"`
	// String and Call are the annotation values in their own columns. They
	// let --format tsv --fields address,text,string,call select annotations
	// without parsing the annotations array.
	String string `json:"string,omitempty"`
	Call   string `json:"call,omitempty"`
}

// Coverage states what one xref scan actually covered. A zero-ref answer
// with Complete=true means the selected sources were scanned and found
// nothing; Complete=false names the missing source.
// EntryReport is the entry-to-main chain recovered from the process entry
// stub. StartMainCall is the resolved __libc_start_main call; Main is the
// address loaded into the first argument; Args records the argument registers
// at the call site.
type EntryReport struct {
	Entry         EntryInfo         `json:"entry"`
	StartMainCall *StartMainCall    `json:"start_main_call,omitempty"`
	Main          *MainCandidate    `json:"main,omitempty"`
	Args          map[string]string `json:"args,omitempty"`
	Confidence    string            `json:"confidence,omitempty"`
	Note          string            `json:"note,omitempty"`
}

type StartMainCall struct {
	Address        uint64 `json:"address"`
	CallTarget     uint64 `json:"call_target,omitempty"`
	CallTargetName string `json:"call_target_name,omitempty"`
	Instruction    string `json:"instruction,omitempty"`
}

type MainCandidate struct {
	Address    uint64 `json:"address"`
	Name       string `json:"name,omitempty"`
	Size       uint64 `json:"size,omitempty"`
	Source     string `json:"source,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	Symbol     bool   `json:"symbol,omitempty"`
}

// IATInfo is one import address table range.
type IATInfo struct {
	Address uint64 `json:"address"`
	Size    uint64 `json:"size"`
	Source  string `json:"source,omitempty"`
}

type DebuglinkInfo struct {
	Name        string `json:"name"`
	CRC32       uint32 `json:"crc32,omitempty"`
	Found       bool   `json:"found"`
	Path        string `json:"path,omitempty"`
	Verified    bool   `json:"verified"`
	CRC32Match  bool   `json:"crc32_match"`
	ActualCRC32 uint32 `json:"actual_crc32,omitempty"`
}

type ProgramHeader struct {
	Type     uint32 `json:"type"`
	TypeName string `json:"type_name,omitempty"`
	Flags    uint32 `json:"flags"`
	Offset   uint64 `json:"offset"`
	Vaddr    uint64 `json:"vaddr"`
	Paddr    uint64 `json:"paddr"`
	FileSize uint64 `json:"file_size"`
	MemSize  uint64 `json:"mem_size"`
	Align    uint64 `json:"align"`
}

type FDE struct {
	PCBegin uint64 `json:"pc_begin"`
	PCRange uint64 `json:"pc_range"`
}

type CallEdge struct {
	Caller      uint64 `json:"caller"`
	CallerName  string `json:"caller_name,omitempty"`
	Callee      uint64 `json:"callee,omitempty"`
	CalleeName  string `json:"callee_name,omitempty"`
	Site        uint64 `json:"site"`
	SiteOffset  uint64 `json:"site_offset,omitempty"`
	Kind        string `json:"kind"`
	Resolved    bool   `json:"resolved"`
	Instruction string `json:"instruction,omitempty"`
	Depth       int    `json:"depth,omitempty"`
	Indirect    bool   `json:"indirect,omitempty"`
	Slot        uint64 `json:"slot,omitempty"`
}

type Coverage struct {
	RequestedTargets int `json:"requested_targets"`
	// ResolvedStrings counts strings that --from-strings matched. It stays
	// absent for a direct address query, so an empty resolution is explicit.
	ResolvedStrings  *int     `json:"resolved_strings,omitempty"`
	MappedTargets    int      `json:"mapped_targets"`
	MatchedTargets   int      `json:"matched_targets"`
	UnmatchedTargets []string `json:"unmatched_targets"`
	Sources          []string `json:"sources"`
	InstructionScan  bool     `json:"instruction_scan"`
	Relocations      bool     `json:"relocations"`
	GOT              bool     `json:"got"`
	DataPointers     bool     `json:"data_pointers"`
	ScannedSections  int      `json:"scanned_sections"`
	ScannedBytes     uint64   `json:"scanned_bytes"`
	ExecSections     int      `json:"exec_sections"`
	ExecBytes        uint64   `json:"exec_bytes"`
	MaxRefs          int      `json:"max_refs,omitempty"`
	Truncated        bool     `json:"truncated"`
	Complete         bool     `json:"complete"`
	Note             string   `json:"note,omitempty"`
}

// ExtractContext is the bytes immediately before and after one extracted
// value. It is opt-in because the C-string path can otherwise be large.
type ExtractContext struct {
	Size   int            `json:"size"`
	Before *ContextWindow `json:"before,omitempty"`
	After  *ContextWindow `json:"after,omitempty"`
}

// ContextWindow is one printable window around an extraction.
type ContextWindow struct {
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset"`
	Bytes      int    `json:"bytes"`
	Hex        string `json:"hex"`
	ASCII      string `json:"ascii"`
}

// Error is the machine-readable failure. A non-nil Error always pairs with
// OK=false; the process exit code is derived from Code, not from Message.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Backend string `json:"backend,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// DescribeInput fills the shared input block with the full SHA-256. Callers
// that only need to identify the bytes use DescribeInputWith and the lite
// profile.
func DescribeInput(path string) (Input, error) {
	return DescribeInputWith(path, DescribeOptions{FullSHA256: true})
}

// DescribeInputWith fills the shared input block. The lite profile reads the
// stat and a 64 KiB head; the full profile also hashes files up to 512 MiB.
// A larger file is described by size and fingerprint only so one call cannot
// read it twice.
func DescribeInputWith(path string, options DescribeOptions) (Input, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return Input{}, err
	}
	result := Input{Path: path, Size: stat.Size()}
	if abs, err := filepath.Abs(path); err == nil {
		result.AbsPath = abs
	}
	if !stat.Mode().IsRegular() {
		return result, nil
	}
	if stat.Size() > 512<<20 {
		// A huge image still gets a cheap identity from its head.
		return describeHead(path, stat, result, DescribeOptions{})
	}
	return describeHead(path, stat, result, options)
}

// fingerprintBytes bounds the head read that identifies a file cheaply.
const fingerprintBytes = 64 << 10

func describeHead(path string, stat os.FileInfo, result Input, options DescribeOptions) (Input, error) {
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer file.Close()
	head := make([]byte, fingerprintBytes)
	read, err := io.ReadFull(file, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return result, err
	}
	head = head[:read]
	fingerprint := sha256.New()
	fmt.Fprintf(fingerprint, "%d\x00%d\x00", stat.Size(), stat.ModTime().UnixNano())
	_, _ = fingerprint.Write(head)
	result.Fingerprint = hex.EncodeToString(fingerprint.Sum(nil))
	if !options.FullSHA256 {
		return result, nil
	}
	hash := sha256.New()
	_, _ = hash.Write(head)
	if _, err := io.Copy(hash, file); err != nil {
		return result, err
	}
	result.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return result, nil
}

// New returns a report with the version, command and empty diagnostics.
func New(command string) *Report {
	return &Report{
		SchemaVersion:  Version,
		OK:             true,
		Command:        command,
		Symbols:        []Symbol{},
		Functions:      []Function{},
		Sections:       []Section{},
		Xrefs:          []Xref{},
		Constants:      []Constant{},
		Relocations:    []Relocation{},
		Imports:        []ImportRecord{},
		Strings:        []StringRecord{},
		ProgramHeaders: []ProgramHeader{},
		FDEs:           []FDE{},
		Calls:          []CallEdge{},
		Instructions:   []Instruction{},
		Extracts:       []ExtractedData{},
		JumpTables:     []JumpTable{},
		Truncated:      []string{},
		Diagnostics:    []Diagnostic{},
		Stats:          &Stats{},
	}
}

// Normalize fills empty slices and the derived stats counters. It keeps the
// JSON shape stable: a consumer can index every list and read every counter
// without checking whether the field was present.
func (r *Report) Normalize() *Report {
	if r == nil {
		return nil
	}
	if r.Stats == nil {
		r.Stats = &Stats{}
	}
	if r.Stats.Boundaries == nil {
		r.Stats.Boundaries = &BoundaryStats{}
	}
	r.Symbols = nonNilSymbols(r.Symbols)
	r.Functions = nonNilFunctions(r.Functions)
	r.RelatedFunctions = nonNilRelated(r.RelatedFunctions)
	r.Structs = nonNilStructs(r.Structs)
	r.Stack = nonNilStack(r.Stack)
	r.Sections = nonNilSections(r.Sections)
	for index := range r.Sections {
		if r.Sections[index].Flags == nil {
			r.Sections[index].Flags = []string{}
		}
	}
	r.Xrefs = nonNilXrefs(r.Xrefs)
	r.Constants = nonNilConstants(r.Constants)
	r.Relocations = nonNilRelocations(r.Relocations)
	r.Imports = nonNilImports(r.Imports)
	for index := range r.Imports {
		if r.Imports[index].Module == "" {
			r.Imports[index].Module = r.Imports[index].Library
		}
		if r.Imports[index].Library == "" {
			r.Imports[index].Library = r.Imports[index].Module
		}
	}
	r.Reachability = nonNilReachability(r.Reachability)
	r.BoundaryIssues = nonNilBoundaryIssues(r.BoundaryIssues)
	r.Strings = nonNilStrings(r.Strings)
	r.Incomplete = nonNilIncomplete(r.Incomplete)
	r.DataFiles = nonNilDataFiles(r.DataFiles)
	r.Extracts = nonNilExtracts(r.Extracts)
	r.ProgramHeaders = nonNilProgramHeaders(r.ProgramHeaders)
	r.FDEs = nonNilFDEs(r.FDEs)
	r.Calls = nonNilCalls(r.Calls)
	r.JumpTables = nonNilJumpTables(r.JumpTables)
	r.Instructions = nonNilInstructions(r.Instructions)
	r.Diagnostics = nonNilDiagnostics(r.Diagnostics)
	r.Results = nonNilBatchItems(r.Results)
	if r.Truncated == nil {
		r.Truncated = []string{}
	}
	if r.Dynamic != nil {
		if r.Dynamic.Libraries == nil {
			r.Dynamic.Libraries = []string{}
		}
		if r.Dynamic.Symbols == nil {
			r.Dynamic.Symbols = []Symbol{}
		}
	}
	if r.Dump != nil && r.Dump.Lines == nil {
		r.Dump.Lines = []DumpLine{}
	}
	if r.Table != nil {
		if r.Table.Fields == nil {
			r.Table.Fields = []TableField{}
		}
		if r.Table.Rows == nil {
			r.Table.Rows = []map[string]any{}
		}
	}
	if r.Java != nil && r.Java.Classes == nil {
		r.Java.Classes = []JavaClass{}
	}
	// Total is the primary list total. Command-specific totals remain the
	// authority; the list length is the fallback for commands without one.
	switch r.Command {
	case "symbols", "detect":
		r.Stats.Total = r.Stats.SymbolsTotal
	case "functions":
		if r.Stats.FDETotal > 0 && (len(r.FDEs) > 0 || r.CountOnly) {
			r.Stats.Total = r.Stats.FDETotal
		} else {
			r.Stats.Total = r.Stats.FunctionsTotal
		}
	case "xref":
		r.Stats.Total = r.Stats.XrefsTotal
	case "explain":
		r.Stats.Total = r.Stats.FunctionsTotal
	case "constants":
		r.Stats.Total = r.Stats.ConstantsTotal
	case "strings":
		r.Stats.Total = r.Stats.StringsTotal
	case "relocs":
		r.Stats.Total = r.Stats.RelocationsTotal
	case "dynamic":
		if r.Stats.ReachabilityTotal > 0 || len(r.Reachability) > 0 {
			r.Stats.Total = r.Stats.ReachabilityTotal
		} else {
			r.Stats.Total = r.Stats.DynamicSymbols
		}
	case "imports":
		r.Stats.Total = r.Stats.ImportsTotal
	case "sections":
		r.Stats.Total = r.Stats.Sections
	case "calls":
		r.Stats.Total = r.Stats.CallsTotal
	case "batch":
		r.Stats.Total = len(r.Results)
		r.Stats.Returned = len(r.Results)
	}
	return r
}

// MarshalJSON emits the normalized envelope, so every list is [] and every
// counter is present even when its value is zero.
func (r Report) MarshalJSON() ([]byte, error) {
	clone := &r
	clone.Normalize()
	type plain Report
	return json.Marshal((*plain)(clone))
}

func nonNilSymbols(v []Symbol) []Symbol {
	if v == nil {
		return []Symbol{}
	}
	return v
}
func nonNilFunctions(v []Function) []Function {
	if v == nil {
		return []Function{}
	}
	return v
}
func nonNilRelated(v []RelatedFunction) []RelatedFunction {
	if v == nil {
		return []RelatedFunction{}
	}
	return v
}
func nonNilStructs(v []Struct) []Struct {
	if v == nil {
		return []Struct{}
	}
	return v
}
func nonNilStack(v []StackVar) []StackVar {
	if v == nil {
		return []StackVar{}
	}
	return v
}
func nonNilSections(v []Section) []Section {
	if v == nil {
		return []Section{}
	}
	return v
}
func nonNilXrefs(v []Xref) []Xref {
	if v == nil {
		return []Xref{}
	}
	return v
}
func nonNilConstants(v []Constant) []Constant {
	if v == nil {
		return []Constant{}
	}
	return v
}
func nonNilImports(v []ImportRecord) []ImportRecord {
	if v == nil {
		return []ImportRecord{}
	}
	return v
}
func nonNilReachability(v []ImportReachability) []ImportReachability {
	if v == nil {
		return []ImportReachability{}
	}
	return v
}
func nonNilBoundaryIssues(v []BoundaryIssue) []BoundaryIssue {
	if v == nil {
		return []BoundaryIssue{}
	}
	return v
}
func nonNilRelocations(v []Relocation) []Relocation {
	if v == nil {
		return []Relocation{}
	}
	return v
}
func nonNilStrings(v []StringRecord) []StringRecord {
	if v == nil {
		return []StringRecord{}
	}
	return v
}
func nonNilIncomplete(v []Incomplete) []Incomplete {
	if v == nil {
		return []Incomplete{}
	}
	return v
}
func nonNilDataFiles(v []DataFile) []DataFile {
	if v == nil {
		return []DataFile{}
	}
	return v
}
func nonNilExtracts(v []ExtractedData) []ExtractedData {
	if v == nil {
		return []ExtractedData{}
	}
	return v
}
func nonNilProgramHeaders(v []ProgramHeader) []ProgramHeader {
	if v == nil {
		return []ProgramHeader{}
	}
	return v
}
func nonNilFDEs(v []FDE) []FDE {
	if v == nil {
		return []FDE{}
	}
	return v
}
func nonNilCalls(v []CallEdge) []CallEdge {
	if v == nil {
		return []CallEdge{}
	}
	return v
}
func nonNilJumpTables(v []JumpTable) []JumpTable {
	if v == nil {
		return []JumpTable{}
	}
	return v
}
func nonNilInstructions(v []Instruction) []Instruction {
	if v == nil {
		return []Instruction{}
	}
	return v
}
func nonNilDiagnostics(v []Diagnostic) []Diagnostic {
	if v == nil {
		return []Diagnostic{}
	}
	return v
}

func nonNilBatchItems(v []BatchItem) []BatchItem {
	if v == nil {
		return []BatchItem{}
	}
	return v
}

// Fail marks the report as failed and attaches a structured error.
func (r *Report) Fail(code, message string) *Report {
	r.OK = false
	r.Error = &Error{Code: code, Message: message, Backend: r.Backend}
	r.Diagnostics = append(r.Diagnostics, Diagnostic{Severity: "error", Code: code, Message: message})
	return r
}

// AddDiagnostic appends one finding.
func (r *Report) AddDiagnostic(severity, code, message string) {
	r.Diagnostics = append(r.Diagnostics, Diagnostic{Severity: severity, Code: code, Message: message})
}

// MarkTruncated records that a list was cut and why.
func (r *Report) MarkTruncated(field string) {
	for _, item := range r.Truncated {
		if item == field {
			return
		}
	}
	r.Truncated = append(r.Truncated, field)
}
