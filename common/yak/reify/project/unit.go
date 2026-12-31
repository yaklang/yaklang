package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// UnitPage is the list/show layer: function metadata only. It never opens the
// binary and never materialises assembly or LowIR.
type UnitPage struct {
	TargetID    string       `json:"target_id"`
	Binary      BinaryInfo   `json:"binary"`
	Sections    []Section    `json:"sections,omitempty"`
	Units       []Unit       `json:"units"`
	Page        UnitPageInfo `json:"page"`
	Coverage    string       `json:"coverage"`
	Diagnostics []string     `json:"diagnostics,omitempty"`
}

// UnitPageInfo mirrors the entry-layer page contract. NextCursor is the
// keyset form used by the store; NextOffset is provided for offset clients.
type UnitPageInfo struct {
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
	Returned   int    `json:"returned"`
	Total      *int64 `json:"total,omitempty"`
	NextOffset int    `json:"next_offset,omitempty"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

// Unit is the stable, cross-machine identity of one function plus the cache
// state that an entry layer needs before it asks for a lift.
type Unit struct {
	UnitID        string         `json:"unit_id"`
	TargetID      string         `json:"target_id"`
	Kind          string         `json:"kind"`
	Name          string         `json:"name"`
	QualifiedName string         `json:"qualified_name"`
	Address       string         `json:"address"`
	Size          uint64         `json:"size"`
	Range         UnitRange      `json:"range"`
	ParentID      string         `json:"parent_id"`
	Boundary      string         `json:"boundary,omitempty"`
	SymbolSource  string         `json:"symbol_source,omitempty"`
	SelectedBy    string         `json:"selected_by,omitempty"`
	Parsed        FunctionParsed `json:"parsed"`
	Cache         UnitCache      `json:"cache"`
	LegacyIDs     []string       `json:"legacy_ids,omitempty"`
}

// UnitRange is the address range of a native function unit.
type UnitRange struct {
	Kind  string `json:"kind"`
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// UnitCache reports each layer separately. State is missing|stale|cached|
// queued|parsing|failed. A stale row exists but was produced by another
// analyzer/loader version; it is never returned as a cache hit.
type UnitCache struct {
	Assembly LayerCache `json:"assembly"`
	LowIR    LayerCache `json:"lowir"`
	Source   LayerCache `json:"source"`
}

// LayerCache is the state of one function-layer artifact.
type LayerCache struct {
	State           string `json:"state"`
	AnalyzerVersion string `json:"analyzer_version,omitempty"`
	LoaderVersion   string `json:"loader_version,omitempty"`
	ParseMillis     int64  `json:"parse_millis,omitempty"`
	ResultDigest    string `json:"result_digest,omitempty"`
	JobID           string `json:"job_id,omitempty"`
	JobState        string `json:"job_state,omitempty"`
}

// UnitDetail is the show layer. It adds layout and the latest job to the unit
// metadata, and still does not parse code.
type UnitDetail struct {
	TargetID    string      `json:"target_id"`
	Unit        Unit        `json:"unit"`
	Layout      *UnitLayout `json:"layout,omitempty"`
	XRefs       XRefsState  `json:"xrefs"`
	Fields      Capability  `json:"fields"`
	Strings     Capability  `json:"strings"`
	EvidenceIDs []string    `json:"evidence_ids"`
	Diagnostics []string    `json:"diagnostics,omitempty"`
	Coverage    string      `json:"coverage"`
	LatestJob   *JobHandle  `json:"latest_job,omitempty"`
}

// UnitLayout is the file-backed region that contains a unit. It comes from the
// imported section table, so show does not touch the binary.
type UnitLayout struct {
	Section        string `json:"section"`
	SectionAddress uint64 `json:"section_address"`
	SectionSize    uint64 `json:"section_size"`
	FileOffset     uint64 `json:"file_offset"`
	BytesAvailable uint64 `json:"bytes_available"`
	Executable     bool   `json:"executable"`
	Writable       bool   `json:"writable"`
}

// XRefsState is an explicit capability statement. The backend has no xref
// implementation in v2; an empty array would be a false claim.
type XRefsState struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Capability is a field the backend cannot answer yet.
type Capability struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// UnitQuery lists function units. Offset is the zero-based row offset; Cursor
// is the keyset cursor from a previous page. Name/NameContains filter the
// native function name.
type UnitQuery struct {
	Name         string
	NameContains string
	Offset       int
	Limit        int
	Cursor       string
}

const (
	defaultUnitLimit = 50
	maxUnitLimit     = 500
)

func normalizeUnitLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultUnitLimit, nil
	}
	if limit < 0 {
		return 0, queryError("limit", "must not be negative")
	}
	if limit > maxUnitLimit {
		return 0, queryError("limit", "%d exceeds the %d row maximum", limit, maxUnitLimit)
	}
	return limit, nil
}

// TargetID is the canonical content identity used by the entry layer.
func TargetID(projectID string) string { return "tgt:sha256:" + projectID }

// ModuleUnitID names the containing module unit.
func ModuleUnitID(filename string) string { return "unit:module:" + encodeUnitPart(filename) }

const unitNameAllowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._$-"

func encodeUnitPart(value string) string {
	var b strings.Builder
	for index := 0; index < len(value); index++ {
		c := value[index]
		if strings.IndexByte(unitNameAllowed, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

func decodeUnitPart(value string) (string, error) {
	var b strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] != '%' {
			b.WriteByte(value[index])
			continue
		}
		if index+2 >= len(value) {
			return "", fmt.Errorf("truncated percent escape")
		}
		decoded, err := strconv.ParseUint(value[index+1:index+3], 16, 8)
		if err != nil {
			return "", fmt.Errorf("invalid percent escape")
		}
		b.WriteByte(byte(decoded))
		index += 2
	}
	return b.String(), nil
}

// FunctionUnitID is the canonical unit:fn:<addr>:<name> identity. It contains
// no time, random value, or absolute path, so it is stable across machines.
func FunctionUnitID(function Function) string {
	name := function.Name
	if name == "" {
		name = "sub_" + strconv.FormatUint(function.Address, 16)
	}
	return fmt.Sprintf("unit:fn:0x%x:%s", function.Address, encodeUnitPart(name))
}

// ParseFunctionUnitID splits a canonical unit id back into address and name.
func ParseFunctionUnitID(unitID string) (uint64, string, bool) {
	const prefix = "unit:fn:"
	if !strings.HasPrefix(unitID, prefix) {
		return 0, "", false
	}
	rest := strings.TrimPrefix(unitID, prefix)
	colon := strings.IndexByte(rest, ':')
	if colon <= 0 {
		return 0, "", false
	}
	addressText := rest[:colon]
	nameText := rest[colon+1:]
	if hash := strings.IndexByte(nameText, '#'); hash >= 0 {
		nameText = nameText[:hash]
	}
	if strings.HasPrefix(addressText, "0x") || strings.HasPrefix(addressText, "0X") {
		addressText = addressText[2:]
	}
	address, err := strconv.ParseUint(addressText, 16, 64)
	if err != nil {
		return 0, "", false
	}
	name, err := decodeUnitPart(nameText)
	if err != nil {
		return 0, "", false
	}
	return address, name, true
}

// Units lists function units with metadata only.
func (p *Project) Units(ctx context.Context, query UnitQuery) (*UnitPage, error) {
	limit, err := normalizeUnitLimit(query.Limit)
	if err != nil {
		return nil, err
	}
	if query.Offset < 0 {
		return nil, queryError("offset", "must not be negative")
	}
	after, err := decodeCursor(query.Cursor, "function")
	if err != nil {
		return nil, err
	}
	if query.Cursor != "" {
		query.Offset = 0
	}

	where := []string{"binary_id = ?"}
	args := []any{p.binary.ID}
	if query.Name != "" {
		where = append(where, "(name = ? OR mangled = ?)")
		args = append(args, query.Name, query.Name)
	}
	if query.NameContains != "" {
		where = append(where, "(name LIKE ? ESCAPE '\\' OR mangled LIKE ? ESCAPE '\\')")
		pattern := "%" + escapeLike(query.NameContains) + "%"
		args = append(args, pattern, pattern)
	}
	if query.Cursor != "" {
		where = append(where, "id > ?")
		args = append(args, after)
	}
	sqlText := `SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE ` + strings.Join(where, " AND ") + ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	if query.Cursor == "" && query.Offset > 0 {
		sqlText += ` OFFSET ?`
		args = append(args, query.Offset)
	}
	rows, err := p.read.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("reify project: list units: %w", err)
	}
	defer rows.Close()
	functions := make([]Function, 0, limit+1)
	for rows.Next() {
		var function Function
		if err := rows.Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
			&function.Boundary, &function.SymbolSource, &function.SelectedBy); err != nil {
			return nil, fmt.Errorf("reify project: scan unit: %w", err)
		}
		functions = append(functions, function)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: list units: %w", err)
	}
	hasMore := len(functions) > limit
	if hasMore {
		functions = functions[:limit]
	}
	states, err := p.loadUnitStates(ctx, functions)
	if err != nil {
		return nil, err
	}
	units := make([]Unit, 0, len(functions))
	for _, function := range functions {
		units = append(units, p.unitFromFunction(function, states[function.ID]))
	}
	sections, err := p.Sections(ctx)
	if err != nil {
		return nil, err
	}
	page := UnitPage{
		TargetID: TargetID(p.projectID),
		Binary:   p.binary,
		Sections: sections,
		Units:    units,
		Page: UnitPageInfo{
			Offset:   query.Offset,
			Limit:    limit,
			Returned: len(units),
			HasMore:  hasMore,
		},
		Coverage: "complete",
	}
	if query.Cursor == "" && query.Name == "" && query.NameContains == "" {
		total := p.binary.FunctionCount
		page.Page.Total = &total
	}
	if hasMore && len(functions) > 0 {
		page.Page.NextCursor = encodeCursor(functions[len(functions)-1].ID)
		page.Page.NextOffset = query.Offset + len(units)
	}
	return &page, nil
}

// Overview is the first screen: file metadata, section table, and one page of
// function units. It never parses a function and never opens the binary.
func (p *Project) Overview(ctx context.Context) (*UnitPage, error) {
	return p.Units(ctx, UnitQuery{Limit: defaultUnitLimit})
}

// ShowUnit returns one unit's metadata, layout, cache state, and latest job.
// It never parses and never opens the binary.
func (p *Project) ShowUnit(ctx context.Context, ref string) (*UnitDetail, error) {
	function, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	states, err := p.loadUnitStates(ctx, []Function{*function})
	if err != nil {
		return nil, err
	}
	unit := p.unitFromFunction(*function, states[function.ID])
	detail := &UnitDetail{
		TargetID: TargetID(p.projectID),
		Unit:     unit,
		XRefs:    XRefsState{Status: "unavailable", Reason: "xref extraction is not implemented in the native backend"},
		Fields:   Capability{Status: "unavailable", Reason: "struct recovery is not implemented in the native backend"},
		Strings:  Capability{Status: "unavailable", Reason: "string extraction is not implemented in the native backend"},
		Coverage: "complete",
	}
	if p.cacheStale {
		detail.Diagnostics = append(detail.Diagnostics, "stored cache versions differ from this handle; layers will be rebuilt on lift")
	}
	if section, err := p.sectionAt(ctx, function.Address); err == nil && section != nil {
		layout := &UnitLayout{
			Section:        section.Name,
			SectionAddress: section.VirtualAddress,
			SectionSize:    section.FileSize,
			Executable:     section.Executable,
			Writable:       section.Writable,
		}
		if function.Address >= section.VirtualAddress {
			delta := function.Address - section.VirtualAddress
			if delta < section.FileSize {
				layout.FileOffset = section.FileOffset + delta
				available := section.FileSize - delta
				if available > function.Size {
					available = function.Size
				}
				layout.BytesAvailable = available
			}
		}
		detail.Layout = layout
	}
	if job, err := p.latestJob(ctx, function.ID); err == nil {
		detail.LatestJob = job
	} else if err != nil && !isNoRows(err) {
		return nil, err
	}
	return detail, nil
}

// resolveUnit accepts a canonical unit id or the legacy name/address forms.
// ResolveUnit resolves a unit id, name, mangled name, or address. It is the
// public counterpart used by the two-stage show path.
func (p *Project) ResolveUnit(ctx context.Context, ref string) (*Function, error) {
	return p.resolveUnit(ctx, ref)
}

func (p *Project) resolveUnit(ctx context.Context, ref string) (*Function, error) {
	if address, name, ok := ParseFunctionUnitID(ref); ok {
		function, err := p.functionByName(ctx, name)
		if err == nil && function != nil && function.Address == address {
			return function, nil
		}
		if function, err := p.functionAt(ctx, address); err == nil {
			if name == "" || function.Name == name || function.Mangled == name || strings.HasPrefix(name, "sub_") {
				return function, nil
			}
		}
		return nil, fmt.Errorf("%w: %s in %s", ErrNoFunction, ref, p.binary.Filename)
	}
	return p.ResolveFunction(ctx, ref)
}

type unitLayerRow struct {
	analyzer string
	loader   string
	millis   int64
	digest   string
}

type unitStates map[int64]unitLayerState

type unitLayerState struct {
	asm    *unitLayerRow
	lowir  *unitLayerRow
	source *unitLayerRow
}

func (p *Project) loadUnitStates(ctx context.Context, functions []Function) (unitStates, error) {
	states := make(unitStates, len(functions))
	if len(functions) == 0 {
		return states, nil
	}
	ids := make([]string, 0, len(functions))
	for _, function := range functions {
		ids = append(ids, strconv.FormatInt(function.ID, 10))
		states[function.ID] = unitLayerState{}
	}
	placeholders := strings.Repeat("?,", len(ids))
	placeholders = placeholders[:len(placeholders)-1]
	load := func(table, digestColumn, extra string, assign func(*unitLayerState, *unitLayerRow)) error {
		query := fmt.Sprintf(`SELECT function_id, analyzer_version, loader_version, parse_millis, %s FROM %s WHERE function_id IN (%s)%s`,
			digestColumn, table, placeholders, extra)
		args := make([]any, 0, len(functions))
		for _, function := range functions {
			args = append(args, function.ID)
		}
		rows, err := p.read.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("reify project: read %s cache state: %w", table, err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				functionID int64
				row        unitLayerRow
			)
			if err := rows.Scan(&functionID, &row.analyzer, &row.loader, &row.millis, &row.digest); err != nil {
				return fmt.Errorf("reify project: scan %s cache state: %w", table, err)
			}
			state := states[functionID]
			assign(&state, &row)
			states[functionID] = state
		}
		return rows.Err()
	}
	if err := load("asm_artifacts", "text_sha256", "", func(state *unitLayerState, row *unitLayerRow) { state.asm = row }); err != nil {
		return nil, err
	}
	if err := load("lowir_artifacts", "''", "", func(state *unitLayerState, row *unitLayerRow) { state.lowir = row }); err != nil {
		return nil, err
	}
	if err := load("derived_views", "content_sha256", " AND view = 'source' AND options_key = 'default'", func(state *unitLayerState, row *unitLayerRow) { state.source = row }); err != nil {
		return nil, err
	}
	return states, nil
}

func (p *Project) unitFromFunction(function Function, state unitLayerState) Unit {
	cache := UnitCache{
		Assembly: p.layerCache(state.asm),
		LowIR:    p.layerCache(state.lowir),
		Source:   p.layerCache(state.source),
	}
	unit := Unit{
		UnitID:        FunctionUnitID(function),
		TargetID:      TargetID(p.projectID),
		Kind:          "function",
		Name:          function.Name,
		QualifiedName: function.Name,
		Address:       fmt.Sprintf("0x%x", function.Address),
		Size:          function.Size,
		Range:         UnitRange{Kind: "address", Start: function.Address, End: function.Address + function.Size},
		ParentID:      ModuleUnitID(p.binary.Filename),
		Boundary:      function.Boundary,
		SymbolSource:  function.SymbolSource,
		SelectedBy:    function.SelectedBy,
		Parsed: FunctionParsed{
			Assembly: cache.Assembly.State == "cached",
			LowIR:    cache.LowIR.State == "cached",
			Source:   cache.Source.State == "cached",
		},
		Cache:     cache,
		LegacyIDs: []string{fmt.Sprintf("fn:0x%x:%s", function.Address, function.Name)},
	}
	return unit
}

func (p *Project) layerCache(row *unitLayerRow) LayerCache {
	if row == nil {
		return LayerCache{State: "missing"}
	}
	state := "cached"
	if row.analyzer == "" {
		state = "cached"
	} else if row.analyzer != p.options.analyzerVersion || row.loader != p.options.loaderVersion {
		state = "stale"
	}
	digest := row.digest
	if digest != "" && !strings.HasPrefix(digest, "sha256:") {
		digest = "sha256:" + digest
	}
	return LayerCache{
		State:           state,
		AnalyzerVersion: row.analyzer,
		LoaderVersion:   row.loader,
		ParseMillis:     row.millis,
		ResultDigest:    digest,
	}
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
