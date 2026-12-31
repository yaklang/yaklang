package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	defaultPageLimit = 100
	maxPageLimit     = 1000
)

func normalizeLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultPageLimit, nil
	}
	if limit < 0 {
		return 0, queryError("limit", "must not be negative")
	}
	if limit > maxPageLimit {
		return 0, queryError("limit", "%d exceeds the %d row maximum", limit, maxPageLimit)
	}
	return limit, nil
}

func decodeCursor(cursor, order string) (int64, error) {
	if strings.TrimSpace(cursor) == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(cursor, 10, 64)
	if err != nil || value < 0 {
		return 0, queryError("cursor", "%q is not a %s cursor", cursor, order)
	}
	return value, nil
}

func encodeCursor(id int64) string { return strconv.FormatInt(id, 10) }

// Sections lists every section in image order.
func (p *Project) Sections(ctx context.Context) ([]Section, error) {
	rows, err := p.read.QueryContext(ctx, `SELECT id, name, file_offset, file_size, virtual_address, memory_size, flags, writable, executable
		FROM sections WHERE binary_id = ? ORDER BY id`, p.binary.ID)
	if err != nil {
		return nil, fmt.Errorf("reify project: list sections: %w", err)
	}
	defer rows.Close()
	var sections []Section
	for rows.Next() {
		var (
			section    Section
			writable   int
			executable int
		)
		if err := rows.Scan(&section.ID, &section.Name, (*sqliteUint64)(&section.FileOffset), (*sqliteUint64)(&section.FileSize), (*sqliteUint64)(&section.VirtualAddress),
			(*sqliteUint64)(&section.MemorySize), (*sqliteUint64)(&section.Flags), &writable, &executable); err != nil {
			return nil, fmt.Errorf("reify project: scan section: %w", err)
		}
		section.Writable = writable != 0
		section.Executable = executable != 0
		sections = append(sections, section)
	}
	return sections, rows.Err()
}

// SymbolColumns is the projection shared by the symbol scanners.
const symbolColumns = `id, name, mangled, address, size, kind, imported, library, source, convention, identity`

func scanSymbol(scanner interface{ Scan(...any) error }) (Symbol, error) {
	var (
		symbol   Symbol
		imported int
	)
	err := scanner.Scan(&symbol.ID, &symbol.Name, &symbol.Mangled, (*sqliteUint64)(&symbol.Address), (*sqliteUint64)(&symbol.Size), &symbol.Kind,
		&imported, &symbol.Library, &symbol.Source, &symbol.Convention, &symbol.Identity)
	symbol.Imported = imported != 0
	return symbol, err
}

// Symbols lists symbols with keyset pagination. The cursor is the last id of
// the previous page, so concurrent inserts cannot shift the page boundary.
func (p *Project) Symbols(ctx context.Context, query SymbolQuery) (*Page[Symbol], error) {
	limit, err := normalizeLimit(query.Limit)
	if err != nil {
		return nil, err
	}
	cursor, err := decodeCursor(query.Cursor, "symbol")
	if err != nil {
		return nil, err
	}

	conditions := []string{"binary_id = ?", "id > ?"}
	args := []any{p.binary.ID, cursor}
	if query.Name != "" {
		conditions = append(conditions, "(name = ? OR mangled = ?)")
		args = append(args, query.Name, query.Name)
	}
	if query.NameContains != "" {
		conditions = append(conditions, `name LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(query.NameContains)+"%")
	}
	if query.Kind != "" {
		conditions = append(conditions, "kind = ?")
		args = append(args, query.Kind)
	}
	if query.Imported != nil {
		conditions = append(conditions, "imported = ?")
		args = append(args, boolToInt(*query.Imported))
	}
	if query.MinAddress > 0 {
		conditions = append(conditions, "address >= ?")
		args = append(args, int64(query.MinAddress))
	}
	if query.MaxAddress > 0 {
		conditions = append(conditions, "address <= ?")
		args = append(args, int64(query.MaxAddress))
	}
	args = append(args, limit+1)
	statement := `SELECT ` + symbolColumns + ` FROM symbols WHERE ` + strings.Join(conditions, " AND ") + ` ORDER BY id LIMIT ?`
	rows, err := p.read.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("reify project: list symbols: %w", err)
	}
	defer rows.Close()
	items := make([]Symbol, 0, limit)
	for rows.Next() {
		symbol, err := scanSymbol(rows)
		if err != nil {
			return nil, fmt.Errorf("reify project: scan symbol: %w", err)
		}
		items = append(items, symbol)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: list symbols: %w", err)
	}
	page := &Page[Symbol]{Limit: limit}
	if len(items) > limit {
		items = items[:limit]
		page.NextCursor = encodeCursor(items[len(items)-1].ID)
	}
	page.Items = items
	return page, nil
}

// Functions lists function boundaries with keyset pagination.
func (p *Project) Functions(ctx context.Context, query FunctionQuery) (*Page[Function], error) {
	limit, err := normalizeLimit(query.Limit)
	if err != nil {
		return nil, err
	}
	cursor, err := decodeCursor(query.Cursor, "function")
	if err != nil {
		return nil, err
	}
	conditions := []string{"f.binary_id = ?", "f.id > ?"}
	args := []any{p.options.analyzerVersion, p.options.analyzerVersion, p.options.analyzerVersion, p.binary.ID, cursor}
	if query.Name != "" {
		conditions = append(conditions, "(f.name = ? OR f.mangled = ?)")
		args = append(args, query.Name, query.Name)
	}
	if query.NameContains != "" {
		conditions = append(conditions, `f.name LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(query.NameContains)+"%")
	}
	if query.MinAddress > 0 {
		conditions = append(conditions, "f.address >= ?")
		args = append(args, int64(query.MinAddress))
	}
	if query.MaxAddress > 0 {
		conditions = append(conditions, "f.address <= ?")
		args = append(args, int64(query.MaxAddress))
	}
	args = append(args, limit+1)
	statement := `SELECT f.id, f.name, f.mangled, f.address, f.size, f.boundary, f.symbol_source, f.selected_by,
		EXISTS(SELECT 1 FROM asm_artifacts a WHERE a.function_id = f.id AND a.analyzer_version = ?),
		EXISTS(SELECT 1 FROM lowir_artifacts l WHERE l.function_id = f.id AND l.analyzer_version = ?),
		EXISTS(SELECT 1 FROM derived_views v WHERE v.function_id = f.id AND v.view = 'source' AND v.options_key = 'default' AND v.analyzer_version = ?)
		FROM functions f WHERE ` + strings.Join(conditions, " AND ") + ` ORDER BY f.id LIMIT ?`
	rows, err := p.read.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("reify project: list functions: %w", err)
	}
	defer rows.Close()
	items := make([]Function, 0, limit)
	for rows.Next() {
		var (
			function                    Function
			hasASM, hasLowIR, hasSource int
		)
		if err := rows.Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
			&function.Boundary, &function.SymbolSource, &function.SelectedBy, &hasASM, &hasLowIR, &hasSource); err != nil {
			return nil, fmt.Errorf("reify project: scan function: %w", err)
		}
		function.Parsed = FunctionParsed{Assembly: hasASM != 0, LowIR: hasLowIR != 0, Source: hasSource != 0}
		items = append(items, function)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: list functions: %w", err)
	}
	page := &Page[Function]{Limit: limit}
	if len(items) > limit {
		items = items[:limit]
		page.NextCursor = encodeCursor(items[len(items)-1].ID)
	}
	page.Items = items
	return page, nil
}

// Relocations lists relocations with keyset pagination.
func (p *Project) Relocations(ctx context.Context, limit int, cursor string) (*Page[Relocation], error) {
	normalized, err := normalizeLimit(limit)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(cursor, "relocation")
	if err != nil {
		return nil, err
	}
	rows, err := p.read.QueryContext(ctx, `SELECT id, address, value, symbol FROM relocations
		WHERE binary_id = ? AND id > ? ORDER BY id LIMIT ?`, p.binary.ID, after, normalized+1)
	if err != nil {
		return nil, fmt.Errorf("reify project: list relocations: %w", err)
	}
	defer rows.Close()
	items := make([]Relocation, 0, normalized)
	for rows.Next() {
		var relocation Relocation
		if err := rows.Scan(&relocation.ID, (*sqliteUint64)(&relocation.Address), (*sqliteUint64)(&relocation.Value), &relocation.Symbol); err != nil {
			return nil, fmt.Errorf("reify project: scan relocation: %w", err)
		}
		items = append(items, relocation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: list relocations: %w", err)
	}
	page := &Page[Relocation]{Limit: normalized}
	if len(items) > normalized {
		items = items[:normalized]
		page.NextCursor = encodeCursor(items[len(items)-1].ID)
	}
	page.Items = items
	return page, nil
}

// ResolveSymbol finds a symbol by exact name, mangled name, or address. The
// address form accepts 0x hex or decimal.
func (p *Project) ResolveSymbol(ctx context.Context, ref string) (*Symbol, error) {
	address, isAddress, err := parseAddressRef(ref)
	if err != nil {
		return nil, err
	}
	if isAddress {
		row := p.read.QueryRowContext(ctx, `SELECT `+symbolColumns+` FROM symbols
			WHERE binary_id = ? AND address = ? ORDER BY imported ASC, id ASC LIMIT 1`, p.binary.ID, int64(address))
		symbol, err := scanSymbol(row)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("reify project: symbol at 0x%x not found in %s", address, p.binary.Filename)
		}
		if err != nil {
			return nil, fmt.Errorf("reify project: resolve symbol: %w", err)
		}
		return &symbol, nil
	}
	row := p.read.QueryRowContext(ctx, `SELECT `+symbolColumns+` FROM (
		SELECT `+symbolColumns+`, 0 AS rank FROM symbols WHERE binary_id = ? AND name = ?
		UNION ALL
		SELECT `+symbolColumns+`, 1 AS rank FROM symbols WHERE binary_id = ? AND mangled = ?
		) ORDER BY imported ASC, rank ASC, id ASC LIMIT 1`, p.binary.ID, ref, p.binary.ID, ref)
	symbol, err := scanSymbol(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reify project: symbol %q not found in %s (use Symbols with name_contains to search)",
			ref, p.binary.Filename)
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve symbol: %w", err)
	}
	return &symbol, nil
}

// ResolveFunction finds a function boundary by name, mangled name, or address.
// A name that matches a symbol alias resolves through the symbol address.
func (p *Project) ResolveFunction(ctx context.Context, ref string) (*Function, error) {
	address, isAddress, err := parseAddressRef(ref)
	if err != nil {
		return nil, err
	}
	if isAddress {
		return p.functionAt(ctx, address)
	}
	function, err := p.functionByName(ctx, ref)
	if err != nil {
		return nil, err
	}
	if function != nil {
		if err := p.attachParsed(ctx, function); err != nil {
			return nil, err
		}
		return function, nil
	}
	symbol, err := p.ResolveSymbol(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("%w: %q in %s", ErrNoFunction, ref, p.binary.Filename)
	}
	function, err = p.functionAt(ctx, symbol.Address)
	if err != nil {
		return nil, fmt.Errorf("%w: symbol %q at 0x%x has no bounded function", ErrNoFunction, ref, symbol.Address)
	}
	return function, nil
}

func (p *Project) functionByName(ctx context.Context, name string) (*Function, error) {
	rows, err := p.read.QueryContext(ctx, `SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE binary_id = ? AND name = ?
		UNION ALL
		SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE binary_id = ? AND mangled = ? AND mangled != name
		ORDER BY address, id LIMIT 2`, p.binary.ID, name, p.binary.ID, name)
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve function: %w", err)
	}
	defer rows.Close()
	var found []Function
	for rows.Next() {
		var function Function
		if err := rows.Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
			&function.Boundary, &function.SymbolSource, &function.SelectedBy); err != nil {
			return nil, fmt.Errorf("reify project: scan function: %w", err)
		}
		found = append(found, function)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: resolve function: %w", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

func (p *Project) functionByID(ctx context.Context, id int64) (*Function, error) {
	row := p.read.QueryRowContext(ctx, `SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE id = ? AND binary_id = ?`, id, p.binary.ID)
	var function Function
	err := row.Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
		&function.Boundary, &function.SymbolSource, &function.SelectedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: function id %d in %s", ErrNoFunction, id, p.binary.Filename)
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: read function: %w", err)
	}
	if err := p.attachParsed(ctx, &function); err != nil {
		return nil, err
	}
	return &function, nil
}

func (p *Project) functionAt(ctx context.Context, address uint64) (*Function, error) {
	// Function boundaries are mostly contiguous, so the nearest preceding
	// boundary is the usual answer. Check a few rows to tolerate gaps and
	// overlapping regions without sorting the whole table.
	rows, err := p.read.QueryContext(ctx, `SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE binary_id = ? AND address <= ? ORDER BY address DESC, id DESC LIMIT 8`,
		p.binary.ID, int64(address))
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve function: %w", err)
	}
	var candidates []Function
	for rows.Next() {
		var function Function
		if err := rows.Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
			&function.Boundary, &function.SymbolSource, &function.SelectedBy); err != nil {
			rows.Close()
			return nil, fmt.Errorf("reify project: resolve function: %w", err)
		}
		candidates = append(candidates, function)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("reify project: resolve function: %w", err)
	}
	rows.Close()
	for index := range candidates {
		function := &candidates[index]
		if function.Address <= address && address < function.Address+function.Size {
			if err := p.attachParsed(ctx, function); err != nil {
				return nil, err
			}
			return function, nil
		}
	}
	// A gap or an overlap can leave the nearest boundaries non-containing.
	// Fall back to a filtered lookup; the address index bounds the range.
	var function Function
	err = p.read.QueryRowContext(ctx, `SELECT id, name, mangled, address, size, boundary, symbol_source, selected_by
		FROM functions WHERE binary_id = ? AND address <= ? AND address + size > ?
		ORDER BY address DESC, id DESC LIMIT 1`, p.binary.ID, int64(address), int64(address)).
		Scan(&function.ID, &function.Name, &function.Mangled, (*sqliteUint64)(&function.Address), (*sqliteUint64)(&function.Size),
			&function.Boundary, &function.SymbolSource, &function.SelectedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: no function contains 0x%x in %s", ErrNoFunction, address, p.binary.Filename)
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve function: %w", err)
	}
	if err := p.attachParsed(ctx, &function); err != nil {
		return nil, err
	}
	return &function, nil
}

func (p *Project) attachParsed(ctx context.Context, function *Function) error {
	var hasASM, hasLowIR, hasSource int
	err := p.read.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM asm_artifacts a WHERE a.function_id = ? AND a.analyzer_version = ? AND a.loader_version = ?),
		EXISTS(SELECT 1 FROM lowir_artifacts l WHERE l.function_id = ? AND l.analyzer_version = ? AND l.loader_version = ?),
		EXISTS(SELECT 1 FROM derived_views v WHERE v.function_id = ? AND v.view = 'source' AND v.options_key = 'default' AND v.analyzer_version = ? AND v.loader_version = ?)`,
		function.ID, p.options.analyzerVersion, p.options.loaderVersion,
		function.ID, p.options.analyzerVersion, p.options.loaderVersion,
		function.ID, p.options.analyzerVersion, p.options.loaderVersion).
		Scan(&hasASM, &hasLowIR, &hasSource)
	if err != nil {
		return fmt.Errorf("reify project: read function layer state: %w", err)
	}
	function.Parsed = FunctionParsed{Assembly: hasASM != 0, LowIR: hasLowIR != 0, Source: hasSource != 0}
	return nil
}

func parseAddressRef(ref string) (uint64, bool, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return 0, false, queryError("function", "empty reference")
	}
	if strings.HasPrefix(trimmed, "0x") || strings.HasPrefix(trimmed, "0X") {
		address, err := strconv.ParseUint(trimmed[2:], 16, 64)
		if err != nil {
			return 0, false, queryError("address", "%q is not hexadecimal", ref)
		}
		return address, true, nil
	}
	if isDecimal(trimmed) {
		address, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return 0, false, queryError("address", "%q is not decimal", ref)
		}
		return address, true, nil
	}
	return 0, false, nil
}

func isDecimal(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return len(value) > 0
}

// AddressMap resolves an address to its section, file offset, function, and
// cached instruction rows. A stripped binary still answers the first three from
// base metadata.
func (p *Project) AddressMap(ctx context.Context, address uint64) (*AddressMapping, error) {
	mapping := &AddressMapping{Address: address}
	section, err := p.sectionAt(ctx, address)
	if err != nil {
		return nil, err
	}
	mapping.Section = section
	if section != nil && address >= section.VirtualAddress && address-section.VirtualAddress < section.FileSize {
		offset := section.FileOffset + (address - section.VirtualAddress)
		mapping.FileOffset = &offset
	}
	if function, err := p.functionAt(ctx, address); err == nil {
		mapping.Function = function
		instruction, lowInstruction, err := p.instructionAt(ctx, function, address)
		if err != nil {
			return nil, err
		}
		mapping.Instruction = instruction
		mapping.LowIRInstruction = lowInstruction
	} else if !errors.Is(err, ErrNoFunction) {
		return nil, err
	}
	return mapping, nil
}

func (p *Project) sectionAt(ctx context.Context, address uint64) (*Section, error) {
	row := p.read.QueryRowContext(ctx, `SELECT id, name, file_offset, file_size, virtual_address, memory_size, flags, writable, executable
		FROM sections WHERE binary_id = ? AND virtual_address <= ? AND virtual_address + memory_size > ?
		ORDER BY virtual_address DESC LIMIT 1`, p.binary.ID, int64(address), int64(address))
	var (
		section    Section
		writable   int
		executable int
	)
	err := row.Scan(&section.ID, &section.Name, (*sqliteUint64)(&section.FileOffset), (*sqliteUint64)(&section.FileSize), (*sqliteUint64)(&section.VirtualAddress),
		(*sqliteUint64)(&section.MemorySize), (*sqliteUint64)(&section.Flags), &writable, &executable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve section: %w", err)
	}
	section.Writable = writable != 0
	section.Executable = executable != 0
	return &section, nil
}

func escapeLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}
