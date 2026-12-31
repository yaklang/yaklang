package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

const maxToolAddrsFileBytes = 4 << 20

// InspectParams is the shared reify_inspect contract.
type InspectParams struct {
	Path            string  `json:"path"`
	View            string  `json:"view,omitempty"`
	Detail          string  `json:"detail,omitempty"`
	Summary         bool    `json:"summary,omitempty"`
	Address         string  `json:"address,omitempty"`
	Limit           int     `json:"limit,omitempty"`
	Offset          int     `json:"offset,omitempty"`
	MaxSymbols      int     `json:"max_symbols,omitempty"`
	SymbolsOffset   int     `json:"symbols_offset,omitempty"`
	Include         string  `json:"include,omitempty"`
	SymbolInclude   string  `json:"symbol_include,omitempty"`
	Kind            string  `json:"kind,omitempty"`
	SymbolKind      string  `json:"symbol_kind,omitempty"`
	Debuglink       string  `json:"debuglink,omitempty"`
	DebugFile       string  `json:"debug_file,omitempty"`
	DebuglinkVerify bool    `json:"debuglink_verify,omitempty"`
	FunctionLimit   int     `json:"function_limit,omitempty"`
	FunctionOffset  int     `json:"function_offset,omitempty"`
	SkipFunctions   bool    `json:"skip_functions,omitempty"`
	Filter          string  `json:"filter,omitempty"`
	FunctionsView   string  `json:"functions_view,omitempty"`
	FunctionsCount  bool    `json:"count,omitempty"`
	CheckBoundary   bool    `json:"check_boundary,omitempty"`
	CheckAddress    string  `json:"check_address,omitempty"`
	ProgramHeaders  bool    `json:"program_headers,omitempty"`
	SectionName     string  `json:"section_name,omitempty"`
	Exec            bool    `json:"exec,omitempty"`
	ExecOnly        bool    `json:"exec_only,omitempty"`
	ImportsWithPLT  bool    `json:"with_plt,omitempty"`
	Reachability    bool    `json:"reachability,omitempty"`
	Loader          string  `json:"loader,omitempty"`
	Arch            string  `json:"arch,omitempty"`
	Bits            int     `json:"bits,omitempty"`
	Endian          string  `json:"endian,omitempty"`
	BaseAddr        string  `json:"base_addr,omitempty"`
	TargetMode      string  `json:"target_mode,omitempty"`
	Store           string  `json:"store,omitempty"`
	Hex             bool    `json:"hex,omitempty"`
	TimeoutSeconds  float64 `json:"timeout_seconds,omitempty"`
	Deterministic   bool    `json:"deterministic,omitempty"`
	NoCache         bool    `json:"no_cache,omitempty"`
	Refresh         bool    `json:"refresh,omitempty"`
	CacheStatus     bool    `json:"cache_status,omitempty"`

	limitSet      bool
	maxSymbolsSet bool
}

// AnalyzeParams is the shared reify_analyze contract.
type AnalyzeParams struct {
	Path               string  `json:"path"`
	Action             string  `json:"action,omitempty"`
	Detail             string  `json:"detail,omitempty"`
	Summary            bool    `json:"summary,omitempty"`
	Function           string  `json:"function,omitempty"`
	Functions          string  `json:"functions,omitempty"`
	Address            string  `json:"address,omitempty"`
	Size               string  `json:"size,omitempty"`
	Range              string  `json:"range,omitempty"`
	All                bool    `json:"all,omitempty"`
	Mode               string  `json:"mode,omitempty"`
	Section            string  `json:"section,omitempty"`
	Callers            bool    `json:"callers,omitempty"`
	Callees            bool    `json:"callees,omitempty"`
	SelfContained      bool    `json:"self_contained,omitempty"`
	ClassScope         bool    `json:"class_scope,omitempty"`
	ClassScopeLimit    int     `json:"class_scope_limit,omitempty"`
	AsmSyntax          string  `json:"asm_syntax,omitempty"`
	Fast               bool    `json:"fast,omitempty"`
	Workers            int     `json:"workers,omitempty"`
	Force              bool    `json:"force,omitempty"`
	NoExterns          bool    `json:"no_externs,omitempty"`
	CodeOnly           bool    `json:"code_only,omitempty"`
	LineAddresses      bool    `json:"line_addresses,omitempty"`
	SourceMap          bool    `json:"sourcemap,omitempty"`
	ExternalData       bool    `json:"external_data,omitempty"`
	InlineData         bool    `json:"inline_data,omitempty"`
	StrictBoundary     bool    `json:"strict_boundary,omitempty"`
	ResolveTargets     bool    `json:"resolve_targets,omitempty"`
	WithFunction       bool    `json:"with_function,omitempty"`
	JumpTables         bool    `json:"jump_tables,omitempty"`
	Annotate           string  `json:"annotate,omitempty"`
	AnnotateOnly       bool    `json:"annotate_only,omitempty"`
	IncludeCallTargets bool    `json:"include_call_targets,omitempty"`
	MaxSymbols         int     `json:"max_symbols,omitempty"`
	Limit              int     `json:"limit,omitempty"`
	Offset             int     `json:"offset,omitempty"`
	MinFields          int     `json:"min_fields,omitempty"`
	MaxStructs         int     `json:"max_structs,omitempty"`
	Struct             string  `json:"struct,omitempty"`
	StructName         string  `json:"struct_name,omitempty"`
	Line               int     `json:"line,omitempty"`
	Inline             bool    `json:"inline,omitempty"`
	Direction          string  `json:"direction,omitempty"`
	Depth              int     `json:"depth,omitempty"`
	Reverse            bool    `json:"reverse,omitempty"`
	Class              string  `json:"class,omitempty"`
	ClassName          string  `json:"class_name,omitempty"`
	Source             bool    `json:"source,omitempty"`
	Decompile          bool    `json:"decompile,omitempty"`
	MaxClasses         int     `json:"max_classes,omitempty"`
	JDKVersion         int     `json:"jdk_version,omitempty"`
	TraceLine          int     `json:"trace_line,omitempty"`
	Loader             string  `json:"loader,omitempty"`
	Arch               string  `json:"arch,omitempty"`
	Bits               int     `json:"bits,omitempty"`
	Endian             string  `json:"endian,omitempty"`
	BaseAddr           string  `json:"base_addr,omitempty"`
	TargetMode         string  `json:"target_mode,omitempty"`
	Store              string  `json:"store,omitempty"`
	DebugFile          string  `json:"debug_file,omitempty"`
	Debuglink          string  `json:"debuglink,omitempty"`
	Hex                bool    `json:"hex,omitempty"`
	TimeoutSeconds     float64 `json:"timeout_seconds,omitempty"`
	Deterministic      bool    `json:"deterministic,omitempty"`
	NoCache            bool    `json:"no_cache,omitempty"`
	Refresh            bool    `json:"refresh,omitempty"`
	CacheStatus        bool    `json:"cache_status,omitempty"`

	limitSet      bool
	maxSymbolsSet bool
	depthSet      bool
}

// SearchParams is the shared reify_search contract.
type SearchParams struct {
	Path               string   `json:"path"`
	Action             string   `json:"action,omitempty"`
	Detail             string   `json:"detail,omitempty"`
	Summary            bool     `json:"summary,omitempty"`
	Value              string   `json:"value,omitempty"`
	Kind               string   `json:"kind,omitempty"`
	MinLen             uint64   `json:"min_len,omitempty"`
	MaxLen             uint64   `json:"max_len,omitempty"`
	Sections           []string `json:"sections,omitempty"`
	Encoding           string   `json:"encoding,omitempty"`
	CaseInsensitive    *bool    `json:"case_insensitive,omitempty"`
	CaseSensitive      bool     `json:"case_sensitive,omitempty"`
	Substring          bool     `json:"substring,omitempty"`
	Regex              bool     `json:"regex,omitempty"`
	MaxRawBytes        uint64   `json:"max_raw_bytes,omitempty"`
	MaxPreview         uint64   `json:"max_preview,omitempty"`
	Around             int      `json:"around,omitempty"`
	WithRefs           bool     `json:"with_refs,omitempty"`
	WithXrefs          bool     `json:"with_xrefs,omitempty"`
	UsedBy             string   `json:"used_by,omitempty"`
	Count              int      `json:"count,omitempty"`
	StringsCount       bool     `json:"strings_count,omitempty"`
	Limit              int      `json:"limit,omitempty"`
	Offset             int      `json:"offset,omitempty"`
	Address            string   `json:"address,omitempty"`
	Addresses          []string `json:"addresses,omitempty"`
	AddrsFile          string   `json:"addrs_file,omitempty"`
	Range              string   `json:"range,omitempty"`
	Section            string   `json:"section,omitempty"`
	Symbol             string   `json:"symbol,omitempty"`
	Context            int      `json:"context,omitempty"`
	Size               uint64   `json:"size,omitempty"`
	MaxBytes           uint64   `json:"max_bytes,omitempty"`
	Endian             string   `json:"endian,omitempty"`
	FileOffset         bool     `json:"file_offset,omitempty"`
	Clamp              bool     `json:"clamp,omitempty"`
	Sources            string   `json:"sources,omitempty"`
	MaxRefs            int      `json:"max_refs,omitempty"`
	WithValues         bool     `json:"with_values,omitempty"`
	FromStrings        string   `json:"from_strings,omitempty"`
	Stride             uint64   `json:"stride,omitempty"`
	Fields             []string `json:"fields,omitempty"`
	ResolveRelocations bool     `json:"resolve_relocations,omitempty"`
	DerefString        bool     `json:"deref_string,omitempty"`
	AllowZeroRows      bool     `json:"allow_zero_rows,omitempty"`
	Loader             string   `json:"loader,omitempty"`
	Arch               string   `json:"arch,omitempty"`
	Bits               int      `json:"bits,omitempty"`
	BaseAddr           string   `json:"base_addr,omitempty"`
	TargetMode         string   `json:"target_mode,omitempty"`
	Store              string   `json:"store,omitempty"`
	DebugFile          string   `json:"debug_file,omitempty"`
	Debuglink          string   `json:"debuglink,omitempty"`
	Hex                bool     `json:"hex,omitempty"`
	TimeoutSeconds     float64  `json:"timeout_seconds,omitempty"`
	Deterministic      bool     `json:"deterministic,omitempty"`
	NoCache            bool     `json:"no_cache,omitempty"`
	Refresh            bool     `json:"refresh,omitempty"`
	CacheStatus        bool     `json:"cache_status,omitempty"`

	limitSet bool
}

// ProjectParams is the shared reify_project contract.
type ProjectParams struct {
	Op             string  `json:"op,omitempty"`
	Action         string  `json:"action,omitempty"`
	Summary        bool    `json:"summary,omitempty"`
	Path           string  `json:"path,omitempty"`
	Store          string  `json:"store,omitempty"`
	ProjectID      string  `json:"project_id,omitempty"`
	ID             string  `json:"id,omitempty"`
	Function       string  `json:"function,omitempty"`
	All            bool    `json:"all,omitempty"`
	Force          bool    `json:"force,omitempty"`
	MaxFunctions   int     `json:"max_functions,omitempty"`
	Mode           string  `json:"mode,omitempty"`
	Limit          int     `json:"limit,omitempty"`
	Offset         int     `json:"offset,omitempty"`
	MaxSize        string  `json:"max_size,omitempty"`
	OlderThan      string  `json:"older_than,omitempty"`
	DryRun         *bool   `json:"dry_run,omitempty"`
	Binary         string  `json:"binary,omitempty"`
	Workers        int     `json:"workers,omitempty"`
	Fast           bool    `json:"fast,omitempty"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
	Hex            bool    `json:"hex,omitempty"`
	Deterministic  bool    `json:"deterministic,omitempty"`
	NoCache        bool    `json:"no_cache,omitempty"`
	Refresh        bool    `json:"refresh,omitempty"`
	CacheStatus    bool    `json:"cache_status,omitempty"`

	limitSet bool
}

func parseToolAddress(value string) (uint64, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return 0, errors.New("address is required")
	}
	if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
		parsed, err := strconv.ParseUint(text[2:], 16, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid address %q", value)
		}
		return parsed, nil
	}
	parsed, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid address %q", value)
	}
	return parsed, nil
}

func parseOptionalToolAddress(value string) (uint64, bool, error) {
	if strings.TrimSpace(value) == "" {
		return 0, false, nil
	}
	parsed, err := parseToolAddress(value)
	return parsed, true, err
}

func parseToolSize(value string) (uint64, bool, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return 0, false, nil
	}
	parsed, err := strconv.ParseUint(text, 0, 64)
	if err != nil {
		return 0, true, fmt.Errorf("invalid size %q", value)
	}
	return parsed, true, nil
}

func toolTimeout(seconds float64, fallback time.Duration, minSeconds, maxSeconds float64) (time.Duration, error) {
	if seconds == 0 {
		return fallback, nil
	}
	if seconds < minSeconds || (maxSeconds > 0 && seconds > maxSeconds) {
		if maxSeconds > 0 {
			return 0, fmt.Errorf("timeout_seconds must be between %g and %g", minSeconds, maxSeconds)
		}
		return 0, fmt.Errorf("timeout_seconds must be at least %g", minSeconds)
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

func validateToolDetail(detail string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(detail)) {
	case "":
		return "", nil
	case "full", "summary", "body":
		return strings.ToLower(strings.TrimSpace(detail)), nil
	default:
		return "", fmt.Errorf("invalid detail %q (want summary, body or full)", detail)
	}
}

func validateToolEndian(endian string) error {
	switch strings.ToLower(strings.TrimSpace(endian)) {
	case "", "little", "le", "lsb", "big", "be", "msb":
		return nil
	default:
		return fmt.Errorf("invalid endian %q (want little or big)", endian)
	}
}

func applyCommonToolOptions(o *Options, loader, arch string, bits int, endian, baseAddr, targetMode, store string) error {
	if bits != 0 && bits != 16 && bits != 32 && bits != 64 {
		return fmt.Errorf("invalid bits %d (want 16, 32 or 64)", bits)
	}
	if err := validateToolEndian(endian); err != nil {
		return err
	}
	o.Format = loader
	o.Arch = arch
	o.Bits = bits
	o.TargetEndian = endian
	o.TargetMode = targetMode
	o.ProjectStore = store
	if strings.TrimSpace(baseAddr) != "" {
		parsed, err := parseToolAddress(baseAddr)
		if err != nil {
			return fmt.Errorf("invalid base_addr: %w", err)
		}
		o.BaseAddr = parsed
		o.HasBaseAddr = true
	}
	return nil
}

func renderToolReport(report *schema.Report, detail string, summary, hex bool, limit, offset int) (map[string]any, *schema.Report, error) {
	if report == nil {
		return nil, nil, errors.New("empty report")
	}
	if detail != "" {
		report = ApplyDetail(report, detail)
	}
	value, err := schema.OutputValue(report)
	if err != nil {
		return nil, report, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, report, fmt.Errorf("unexpected report shape %T", value)
	}
	applyToolProjection(object, report.Command, limit, offset, summary, hex)
	schema.MeasureOutput(object, report, summary)
	return object, report, nil
}

func newErrorReport(command, code, message string) *schema.Report {
	report := schema.New(command)
	report.Backend = schema.BackendYaklangReify
	report.Fail(code, message)
	return report
}

// RunInspect executes one reify_inspect view through the shared service layer.
func RunInspect(ctx context.Context, params InspectParams) (map[string]any, *schema.Report, error) {
	if strings.TrimSpace(params.Path) == "" {
		return nil, nil, errors.New("path is required")
	}
	detail, err := validateToolDetail(params.Detail)
	if err != nil {
		return nil, nil, err
	}
	if detail == "" {
		detail = "summary"
	}
	view := strings.ToLower(strings.TrimSpace(params.View))
	if view == "" {
		view = "detect"
	}
	switch view {
	case "detect", "entry", "sections", "symbols", "functions", "imports", "relocs", "dynamic", "debuglink", "verify":
	default:
		return nil, nil, fmt.Errorf("unknown inspect view %q", params.View)
	}
	timeout, err := toolTimeout(params.TimeoutSeconds, 60*time.Second, 1, 600)
	if err != nil {
		return nil, nil, err
	}
	var filterAddress uint64
	if view == "sections" && strings.TrimSpace(params.Address) != "" {
		filterAddress, err = parseToolAddress(params.Address)
		if err != nil {
			return nil, nil, err
		}
	}
	o := Options{Timeout: timeout, Deterministic: params.Deterministic,
		NoCache: params.NoCache, Refresh: params.Refresh, CacheStatus: params.CacheStatus,
		DebugFile: params.DebugFile, Debuglink: params.Debuglink,
		MaxSymbols: params.MaxSymbols, SymbolsOffset: params.SymbolsOffset,
		SymbolInclude: params.SymbolInclude, SymbolKind: params.SymbolKind,
		DebuglinkVerify: params.DebuglinkVerify}
	if o.SymbolInclude == "" {
		o.SymbolInclude = params.Include
	}
	if o.SymbolKind == "" {
		o.SymbolKind = params.Kind
	}
	if err := applyCommonToolOptions(&o, params.Loader, params.Arch, params.Bits, params.Endian, params.BaseAddr, params.TargetMode, params.Store); err != nil {
		return nil, nil, err
	}
	outputLimit := defaultToolOutputLimit(view)
	outputOffset := params.Offset
	limitProvided := params.limitSet || params.Limit != 0
	maxSymbolsProvided := params.maxSymbolsSet || params.MaxSymbols != 0
	var report *schema.Report
	switch view {
	case "detect":
		maxSymbols := 500
		if maxSymbolsProvided {
			maxSymbols = params.MaxSymbols
		}
		functionLimit := -1
		if limitProvided {
			functionLimit = params.Limit
		}
		if limitProvided {
			maxSymbols = functionLimit
		} else if functionLimit < 0 {
			functionLimit = 4096
		}
		if maxSymbols == 0 {
			maxSymbols = 200
		}
		if functionLimit == 0 {
			functionLimit = 200
		}
		outputLimit = -1
		if params.limitSet {
			outputLimit = params.Limit
		}
		outputOffset = params.Offset
		o.MaxSymbols = maxSymbols
		o.FunctionLimit = functionLimit
		o.FunctionOffset = params.Offset
		o.SkipFunctions = params.SkipFunctions
		report = Detect(ctx, params.Path, o)
	case "entry":
		maxSymbols := 500
		if maxSymbolsProvided {
			maxSymbols = params.MaxSymbols
		}
		if params.limitSet {
			outputLimit = params.Limit
		}
		o.MaxSymbols = maxSymbols
		report = Entry(ctx, params.Path, o)
	case "sections":
		sectionsLimit := params.Limit
		if sectionsLimit == 0 {
			sectionsLimit = 200
		}
		sectionName := params.SectionName
		if sectionName == "" {
			sectionName = params.Filter
		}
		execOnly := params.Exec || params.ExecOnly
		hasAddress := strings.TrimSpace(params.Address) != ""
		hasFilter := hasAddress || sectionName != "" || execOnly
		o.SectionsProgramHeaders = params.ProgramHeaders
		if hasFilter {
			o.ListLimit, o.ListOffset = -1, 0
			outputLimit = sectionsLimit
			outputOffset = 0
		} else {
			o.ListLimit, o.ListOffset = sectionsLimit, params.Offset
			outputLimit = params.Limit
		}
		report = Sections(ctx, params.Path, o)
		if report.OK && hasFilter {
			filtered := make([]schema.Section, 0, len(report.Sections))
			for _, section := range report.Sections {
				if hasAddress && !(filterAddress >= section.VirtualAddress && filterAddress-section.VirtualAddress < section.Size) {
					continue
				}
				if sectionName != "" && section.Name != sectionName {
					continue
				}
				if execOnly && !section.Executable {
					continue
				}
				filtered = append(filtered, section)
			}
			filteredTotal := len(filtered)
			offset := params.Offset
			if offset < 0 {
				offset = 0
			}
			if offset > filteredTotal {
				offset = filteredTotal
			}
			page := filtered[offset:]
			if sectionsLimit > 0 && len(page) > sectionsLimit {
				page = page[:sectionsLimit]
			}
			report.Sections = page
			if report.Stats != nil {
				report.Stats.Sections = filteredTotal
				report.Stats.Total = filteredTotal
				report.Stats.Returned = len(page)
				report.Stats.Limit = sectionsLimit
			}
			if filteredTotal > offset+len(page) {
				report.MarkTruncated("sections")
			}
			outputLimit = sectionsLimit
			outputOffset = 0
		}
	case "symbols":
		maxSymbols := -1
		if maxSymbolsProvided {
			maxSymbols = params.MaxSymbols
		}
		pageLimit := -1
		if limitProvided {
			pageLimit = params.Limit
		}
		if pageLimit >= 0 && (maxSymbols < 0 || pageLimit < maxSymbols) {
			maxSymbols = pageLimit
		}
		if maxSymbols == 0 {
			maxSymbols = 200
		}
		outputLimit = pageLimit
		outputOffset = params.Offset
		o.MaxSymbols = maxSymbols
		o.SkipFunctions = true
		report = Detect(ctx, params.Path, o)
		report.Command = "symbols"
	case "functions":
		fnLimit := params.Limit
		if fnLimit == 0 {
			fnLimit = 200
		}
		o.Filter = params.Filter
		o.FunctionLimit = fnLimit
		o.FunctionOffset = params.Offset
		o.FunctionsView = params.FunctionsView
		o.FunctionsCount = params.FunctionsCount
		o.FunctionsCheckBoundary = params.CheckBoundary
		o.FunctionsCheckAddress = params.CheckAddress
		if params.CheckAddress == "" {
			o.FunctionsCheckAddress = params.Address
		}
		outputLimit = params.Limit
		report = Functions(ctx, params.Path, o)
	case "imports":
		importsLimit := params.Limit
		if importsLimit == 0 {
			importsLimit = 200
		}
		o.ListLimit, o.ListOffset = importsLimit, params.Offset
		o.ImportsWithPLT = params.ImportsWithPLT
		outputLimit = params.Limit
		report = Imports(ctx, params.Path, o)
	case "relocs":
		relocLimit := params.Limit
		if relocLimit == 0 {
			relocLimit = 200
		}
		o.ListLimit, o.ListOffset = relocLimit, params.Offset
		outputLimit = params.Limit
		report = Relocations(ctx, params.Path, o)
	case "dynamic":
		dynamicLimit := params.Limit
		if dynamicLimit == 0 {
			dynamicLimit = 200
		}
		o.ListLimit, o.ListOffset = dynamicLimit, params.Offset
		o.DynamicReachability = params.Reachability
		outputLimit = params.Limit
		report = Dynamic(ctx, params.Path, o)
	case "debuglink":
		if params.limitSet {
			outputLimit = params.Limit
		}
		report = Debuglink(ctx, params.Path, o)
	case "verify":
		if strings.TrimSpace(params.Address) == "" {
			return nil, nil, errors.New("address is required for verify")
		}
		address, err := parseToolAddress(params.Address)
		if err != nil {
			return nil, nil, err
		}
		if params.limitSet {
			outputLimit = params.Limit
		}
		o.LineAddress = address
		report = Verify(ctx, params.Path, o)
	}
	return renderToolReport(report, detail, params.Summary, params.Hex, outputLimit, outputOffset)
}

// RunAnalyze executes one reify_analyze action through the shared service layer.
func RunAnalyze(ctx context.Context, params AnalyzeParams) (map[string]any, *schema.Report, error) {
	if strings.TrimSpace(params.Path) == "" {
		return nil, nil, errors.New("path is required")
	}
	detail, err := validateToolDetail(params.Detail)
	if err != nil {
		return nil, nil, err
	}
	action := strings.ToLower(strings.TrimSpace(params.Action))
	if action == "" {
		action = "disasm"
	}
	switch action {
	case "disasm", "source", "lift", "structs", "explain", "calls", "trace", "addr2line", "java":
	default:
		return nil, nil, fmt.Errorf("unknown analyze action %q", params.Action)
	}
	if detail == "" {
		className := strings.TrimSpace(params.Class)
		if className == "" {
			className = strings.TrimSpace(params.ClassName)
		}
		if action == "structs" || (action == "java" && className == "") {
			detail = "summary"
		} else {
			detail = "full"
		}
	}
	timeout, err := toolTimeout(params.TimeoutSeconds, 120*time.Second, 1, 600)
	if err != nil {
		return nil, nil, err
	}
	o := Options{Timeout: timeout, Deterministic: params.Deterministic,
		NoCache: params.NoCache, Refresh: params.Refresh, CacheStatus: params.CacheStatus,
		DebugFile: params.DebugFile, Debuglink: params.Debuglink}
	if err := applyCommonToolOptions(&o, params.Loader, params.Arch, params.Bits, params.Endian, params.BaseAddr, params.TargetMode, params.Store); err != nil {
		return nil, nil, err
	}
	outputLimit := defaultToolOutputLimit(action)
	outputOffset := params.Offset
	limitProvided := params.limitSet || params.Limit != 0
	maxSymbolsProvided := params.maxSymbolsSet || params.MaxSymbols != 0
	if limitProvided {
		outputLimit = params.Limit
	}
	var report *schema.Report
	switch action {
	case "disasm":
		address := strings.TrimSpace(params.Address)
		size := strings.TrimSpace(params.Size)
		rangeValue := strings.TrimSpace(params.Range)
		functions := strings.TrimSpace(params.Functions)
		if rangeValue != "" && (address != "" || size != "") {
			return nil, nil, errors.New("range is mutually exclusive with address and size")
		}
		if params.Function != "" && (address != "" || size != "" || rangeValue != "" || params.All) {
			return nil, nil, errors.New("function is mutually exclusive with address, size, range and all")
		}
		if functions != "" && (params.Function != "" || address != "" || size != "" || rangeValue != "" || params.All) {
			return nil, nil, errors.New("functions is mutually exclusive with function, address, size, range and all")
		}
		if address != "" {
			if _, err := parseToolAddress(address); err != nil {
				return nil, nil, err
			}
		}
		if size != "" {
			if _, _, err := parseToolSize(size); err != nil {
				return nil, nil, err
			}
		}
		if rangeValue != "" {
			start, end, rangeErr := ParseAddressRange(rangeValue)
			if rangeErr != nil {
				return nil, nil, rangeErr
			}
			address = fmt.Sprintf("0x%x", start)
			size = fmt.Sprintf("0x%x", end-start)
		}
		o.MaxSymbols = -1
		o.Address = address
		o.Size = size
		o.Range = rangeValue
		o.All = params.All
		o.ResolveTargets = params.ResolveTargets
		o.WithFunction = params.WithFunction
		o.JumpTables = params.JumpTables
		o.Annotate = params.Annotate
		o.AnnotateOnly = params.AnnotateOnly
		o.StrictBoundary = params.StrictBoundary
		o.IncludeCallTargets = true
		o.AsmSyntax = params.AsmSyntax
		if o.AsmSyntax == "" {
			o.AsmSyntax = "intel"
		}
		o.Mode = "asm"
		if functions == "" {
			functions = strings.TrimSpace(params.Function)
		}
		if functions != "" {
			names := SplitFunctionList(functions)
			if len(names) == 0 {
				return nil, nil, errors.New("function contains no function names")
			}
			if len(names) > 1 {
				report = DisasmFunctions(ctx, params.Path, names, o)
			} else {
				o.Func = names[0]
				report = Disasm(ctx, params.Path, o)
			}
		} else {
			report = Disasm(ctx, params.Path, o)
		}
	case "source", "lift":
		address, size, rangeValue := strings.TrimSpace(params.Address), strings.TrimSpace(params.Size), strings.TrimSpace(params.Range)
		if rangeValue != "" && (address != "" || size != "") {
			return nil, nil, errors.New("range is mutually exclusive with address and size")
		}
		if rangeValue != "" {
			start, end, err := ParseAddressRange(rangeValue)
			if err != nil {
				return nil, nil, err
			}
			address = fmt.Sprintf("0x%x", start)
			size = fmt.Sprintf("0x%x", end-start)
		}
		if address != "" {
			if _, err := parseToolAddress(address); err != nil {
				return nil, nil, err
			}
		}
		if size != "" {
			if _, _, err := parseToolSize(size); err != nil {
				return nil, nil, err
			}
		}
		mode := strings.ToLower(strings.TrimSpace(params.Mode))
		if action == "source" {
			mode = "source"
		} else if mode == "" {
			mode = "asm"
		}
		asmSyntax := params.AsmSyntax
		if asmSyntax == "" {
			asmSyntax = "intel"
		}
		maxSymbols := -1
		if maxSymbolsProvided {
			maxSymbols = params.MaxSymbols
		}
		o.MaxSymbols = maxSymbols
		o.Mode = mode
		o.Func = params.Function
		o.Address = address
		o.Size = size
		o.Section = params.Section
		o.AsmSyntax = asmSyntax
		o.Callers = params.Callers
		o.Callees = params.Callees
		o.SelfContained = params.SelfContained
		o.ClassScope = params.ClassScope
		o.ClassScopeLimit = params.ClassScopeLimit
		o.StrictBoundary = params.StrictBoundary
		o.Fast = params.Fast
		o.Workers = params.Workers
		o.Force = params.Force
		o.NoExterns = params.NoExterns
		o.CodeOnly = params.CodeOnly || (mode == "source" && detail == "body" && !params.ExternalData)
		o.LineAddresses = params.LineAddresses
		o.SourceMap = params.SourceMap
		o.ExternalData = params.ExternalData
		o.InlineData = params.InlineData
		o.All = params.All
		o.ResolveTargets = params.ResolveTargets
		o.WithFunction = params.WithFunction
		o.JumpTables = params.JumpTables
		report = Lift(ctx, params.Path, o)
		if action == "source" {
			if params.SourceMap {
				FinalizeSourceMap(report)
			}
			report.Command = "source"
		}
	case "structs":
		maxSymbols := 500
		if maxSymbolsProvided {
			maxSymbols = params.MaxSymbols
		}
		o.MaxSymbols = maxSymbols
		o.MinFields = params.MinFields
		o.MaxStructs = params.MaxStructs
		o.Struct = params.Struct
		if o.Struct == "" {
			o.Struct = params.StructName
		}
		o.Func = params.Function
		o.Address = params.Address
		o.Callees = params.Callees
		o.Offset = params.Offset
		o.StructMembers = strings.EqualFold(detail, "full")
		report = Structs(ctx, params.Path, o)
	case "explain":
		if strings.TrimSpace(params.Address) == "" {
			return nil, nil, errors.New("address is required for action=explain")
		}
		o.Address = params.Address
		report = Explain(ctx, params.Path, o)
	case "calls":
		depth := params.Depth
		if depth == 0 && !params.depthSet {
			depth = 1
		}
		o.Func = params.Function
		o.Address = params.Address
		o.CallDirection = params.Direction
		o.CallDepth = depth
		o.CallAll = params.All
		o.CallReverse = params.Reverse
		report = Calls(ctx, params.Path, o)
	case "trace":
		addressSet := strings.TrimSpace(params.Address) != ""
		functionSet := strings.TrimSpace(params.Function) != ""
		line := params.Line
		if line == 0 {
			line = params.TraceLine
		}
		lineSet := line > 0
		switch {
		case addressSet && (functionSet || lineSet):
			return nil, nil, errors.New("address is mutually exclusive with function and line")
		case addressSet:
			if _, err := parseToolAddress(params.Address); err != nil {
				return nil, nil, err
			}
			o.Address = params.Address
			report = TraceAddress(ctx, params.Path, o)
		case functionSet && lineSet:
			o.Mode = "source"
			o.Func = params.Function
			o.TraceLine = line
			o.MaxSymbols = -1
			report = TraceLine(ctx, params.Path, o)
		case functionSet || lineSet:
			return nil, nil, errors.New("trace requires function with line, or address")
		default:
			return nil, nil, errors.New("trace requires address or function+line")
		}
	case "addr2line":
		if strings.TrimSpace(params.Address) == "" {
			return nil, nil, errors.New("address is required for addr2line")
		}
		address, err := parseToolAddress(params.Address)
		if err != nil {
			return nil, nil, err
		}
		o.LineAddress = address
		o.Inline = params.Inline
		report = Addr2Line(ctx, params.Path, o)
	case "java":
		o.Class = params.Class
		if o.Class == "" {
			o.Class = params.ClassName
		}
		o.Source = params.Source || params.Decompile
		o.MaxClasses = params.MaxClasses
		o.JDKVersion = params.JDKVersion
		o.Offset = params.Offset
		report = Java(ctx, params.Path, o)
	}
	return renderToolReport(report, detail, params.Summary, params.Hex, outputLimit, outputOffset)
}

func boundedAddrsReader(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxToolAddrsFileBytes {
		return nil, fmt.Errorf("address file %s exceeds %d bytes", path, maxToolAddrsFileBytes)
	}
	return os.ReadFile(path)
}

// RunSearch executes one reify_search action through the shared service layer.
func RunSearch(ctx context.Context, params SearchParams) (map[string]any, *schema.Report, error) {
	if strings.TrimSpace(params.Path) == "" {
		return nil, nil, errors.New("path is required")
	}
	detail, err := validateToolDetail(params.Detail)
	if err != nil {
		return nil, nil, err
	}
	if detail == "" {
		detail = "full"
	}
	action := strings.ToLower(strings.TrimSpace(params.Action))
	if action == "" {
		action = "search"
	}
	switch action {
	case "search", "constants", "strings", "xref", "extract", "table", "dump":
	default:
		return nil, nil, fmt.Errorf("unknown search action %q", params.Action)
	}
	timeout, err := toolTimeout(params.TimeoutSeconds, 90*time.Second, 1, 600)
	if err != nil {
		return nil, nil, err
	}
	o := Options{Timeout: timeout, Deterministic: params.Deterministic,
		NoCache: params.NoCache, Refresh: params.Refresh, CacheStatus: params.CacheStatus,
		DebugFile: params.DebugFile, Debuglink: params.Debuglink, Endian: params.Endian}
	if err := applyCommonToolOptions(&o, params.Loader, params.Arch, params.Bits, params.Endian, params.BaseAddr, params.TargetMode, params.Store); err != nil {
		return nil, nil, err
	}
	outputLimit := defaultToolOutputLimit(action)
	outputOffset := params.Offset
	limitProvided := params.limitSet || params.Limit != 0
	if limitProvided {
		outputLimit = params.Limit
	}
	if action == "table" && !limitProvided && params.Count != 0 {
		outputLimit = -1
	}
	var report *schema.Report
	switch action {
	case "search", "constants":
		if strings.TrimSpace(params.Value) == "" {
			return nil, nil, errors.New("value is required for search")
		}
		constLimit := params.Limit
		if constLimit == 0 {
			constLimit = 200
		}
		ci := true
		if params.CaseInsensitive != nil {
			ci = *params.CaseInsensitive
		}
		if params.CaseSensitive {
			ci = false
		}
		o.ConstantValue = params.Value
		o.ConstantKind = params.Kind
		o.ConstantMinLen = params.MinLen
		o.ConstantMaxLen = params.MaxLen
		o.ConstantSections = params.Sections
		o.ConstantEncoding = params.Encoding
		o.ConstantCaseInsensitive = ci
		o.ConstantSubstring = params.Substring
		o.ConstantRegex = params.Regex
		o.ConstantLimit = constLimit
		o.ConstantOffset = params.Offset
		o.ConstantMaxRawBytes = params.MaxRawBytes
		o.ConstantMaxPreview = params.MaxPreview
		o.ConstantEndian = params.Endian
		o.ConstantAround = params.Around
		o.ConstantWithRefs = params.WithRefs || params.WithXrefs
		report = Constants(ctx, params.Path, o)
		report.Command = action
	case "strings":
		stringLimit := params.Limit
		if stringLimit == 0 {
			stringLimit = 200
		}
		encoding := params.Encoding
		if encoding == "" {
			encoding = "utf8"
		}
		o.StringsMinLen = params.MinLen
		o.StringsSections = params.Sections
		o.StringsEncoding = encoding
		o.ListLimit = stringLimit
		o.ListOffset = params.Offset
		o.StringsCount = params.StringsCount
		o.StringsUsedBy = params.UsedBy
		o.StringsWithRefs = params.WithRefs || params.WithXrefs
		report = Strings(ctx, params.Path, o)
		outputLimit = params.Limit
		if !limitProvided {
			outputLimit = 200
		}
	case "xref":
		targets, err := ParseAddressInputs(params.Address, strings.Join(params.Addresses, ","), params.AddrsFile, boundedAddrsReader)
		if err != nil {
			return nil, nil, err
		}
		selected, err := ParseXrefSources(params.Sources)
		if err != nil {
			return nil, nil, err
		}
		o.Targets = targets
		o.MaxRefs = params.MaxRefs
		o.XrefWithValues = params.WithValues
		o.XrefFromStrings = params.FromStrings
		o.SkipInstructions = !selected.Instructions
		o.IncludeRelocations = selected.Relocations
		o.IncludeDataPointers = selected.DataPointers
		o.IncludeGOT = selected.GOT
		report = Xref(ctx, params.Path, o)
	case "extract":
		address := params.Address
		size := params.Size
		if params.Range != "" {
			start, end, rangeErr := ParseAddressRange(params.Range)
			if rangeErr != nil {
				return nil, nil, rangeErr
			}
			address = fmt.Sprintf("0x%x", start)
			size = end - start
		}
		addresses, err := ParseAddressInputs(address, strings.Join(params.Addresses, ","), params.AddrsFile, boundedAddrsReader)
		if err != nil {
			return nil, nil, err
		}
		o.Addr = address
		o.ExtractAddresses = addresses
		o.ExtractSection = params.Section
		o.ExtractSymbol = params.Symbol
		o.ExtractContext = params.Context
		o.ExtractKind = params.Kind
		o.ExtractSize = size
		o.MaxBytes = params.MaxBytes
		o.FileOffset = params.FileOffset
		report = Extract(ctx, params.Path, o)
	case "table":
		if strings.TrimSpace(params.Address) == "" {
			return nil, nil, errors.New("address is required for table")
		}
		address, err := parseToolAddress(params.Address)
		if err != nil {
			return nil, nil, err
		}
		o.TableAddress = address
		o.TableStride = params.Stride
		o.TableCount = params.Count
		o.TableFields = params.Fields
		o.TableResolveRelocations = params.ResolveRelocations
		o.TableDerefString = params.DerefString
		o.TableAllowZeroRows = params.AllowZeroRows
		report = Table(ctx, params.Path, o)
	case "dump":
		address := uint64(0)
		if strings.TrimSpace(params.Address) != "" {
			parsed, err := parseToolAddress(params.Address)
			if err != nil {
				return nil, nil, err
			}
			address = parsed
		}
		if params.FileOffset {
			if params.Section != "" {
				return nil, nil, errors.New("file_offset cannot be combined with section")
			}
			var dumpErr error
			report, dumpErr = DumpFileOffset(params.Path, address, params.Size, params.MaxBytes)
			if dumpErr != nil {
				code := schema.CodeBackendFailed
				switch {
				case os.IsNotExist(dumpErr):
					code = schema.CodeInputNotFound
				case errors.Is(dumpErr, context.Canceled), errors.Is(dumpErr, context.DeadlineExceeded):
					code = schema.CodeTimeout
				case strings.Contains(dumpErr.Error(), "exceeds maximum"):
					code = schema.CodeUsage
				case strings.Contains(dumpErr.Error(), "past the end"):
					code = schema.CodeAddrOutOfRange
				}
				report = newErrorReport("dump", code, dumpErr.Error())
			}
		} else {
			o.DumpSection = params.Section
			o.DumpAddress = address
			o.DumpSize = params.Size
			o.DumpMaxBytes = params.MaxBytes
			o.DumpClamp = params.Clamp
			report = Dump(ctx, params.Path, o)
		}
	}
	return renderToolReport(report, detail, params.Summary, params.Hex, outputLimit, outputOffset)
}

// RunProject executes one reify_project operation through the shared service layer.
func RunProject(ctx context.Context, params ProjectParams) (map[string]any, *schema.Report, error) {
	op := strings.ToLower(strings.TrimSpace(params.Op))
	if op == "" {
		op = strings.ToLower(strings.TrimSpace(params.Action))
	}
	if op == "" {
		return nil, nil, errors.New("op is required")
	}
	switch op {
	case "create", "list", "stats", "analyze", "read", "gc":
	default:
		return nil, nil, fmt.Errorf("unknown project op %q", params.Op)
	}
	timeout, err := toolTimeout(params.TimeoutSeconds, 180*time.Second, 1, 600)
	if err != nil {
		return nil, nil, err
	}
	projectID := strings.TrimSpace(params.ProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(params.ID)
	}
	o := Options{Timeout: timeout, Deterministic: params.Deterministic,
		NoCache: params.NoCache, Refresh: params.Refresh, CacheStatus: params.CacheStatus,
		ProjectStore: params.Store, ProjectID: projectID,
		ProjectOffset: params.Offset, Workers: params.Workers, Fast: params.Fast}
	outputLimit := 200
	o.ProjectLimit = 200
	if params.limitSet || params.Limit != 0 {
		outputLimit = params.Limit
		o.ProjectLimit = params.Limit
	}
	outputOffset := params.Offset
	var report *schema.Report
	switch op {
	case "create":
		if strings.TrimSpace(params.Path) == "" {
			return nil, nil, errors.New("path is required for project create")
		}
		o.ProjectBinary = params.Path
		report = ProjectCreate(ctx, o)
	case "list":
		report = ProjectList(ctx, o)
	case "stats":
		report = ProjectStats(ctx, o)
	case "analyze":
		if projectID == "" {
			return nil, nil, errors.New("project_id is required for project analyze")
		}
		if params.Function != "" && params.All {
			return nil, nil, errors.New("project analyze function and all are mutually exclusive")
		}
		o.ProjectFunction = params.Function
		o.ProjectAll = params.All || params.Function == ""
		o.ProjectForce = params.Force
		o.ProjectLimit = params.MaxFunctions
		if o.ProjectLimit == 0 {
			o.ProjectLimit = params.Limit
		}
		report = ProjectAnalyze(ctx, o)
	case "read":
		if projectID == "" {
			return nil, nil, errors.New("project_id is required for project read")
		}
		if strings.TrimSpace(params.Function) == "" {
			return nil, nil, errors.New("function is required for project read")
		}
		mode := strings.ToLower(strings.TrimSpace(params.Mode))
		if mode != "" && mode != "source" && mode != "ssair" {
			return nil, nil, fmt.Errorf("unknown project read mode %q (want source or ssair)", params.Mode)
		}
		o.ProjectFunction = params.Function
		o.ProjectMode = mode
		report = ProjectRead(ctx, o)
	case "gc":
		dryRun := true
		if params.DryRun != nil {
			dryRun = *params.DryRun
		}
		o.ProjectID = projectID
		o.ProjectMaxSize = params.MaxSize
		o.ProjectOlderThan = params.OlderThan
		o.ProjectDryRun = dryRun
		report = ProjectGC(ctx, o)
	}
	return renderToolReport(report, "", params.Summary, params.Hex, outputLimit, outputOffset)
}
