package project

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

const (
	// MaxFunctionBytes bounds one lazy parse so a bogus or oversized symbol
	// cannot pull a huge region into memory.
	MaxFunctionBytes = 64 << 10
	// MinFunctionBytes is the smallest region worth disassembling.
	MinFunctionBytes = 2
)

// metadata is everything the base layer keeps from one loader pass.
type metadata struct {
	binary      BinaryInfo
	sections    []Section
	symbols     []Symbol
	functions   []Function
	relocations []Relocation
}

// extractMetadata reads container/header/symbol metadata only. It never
// disassembles or lifts, which is what makes import cheap.
func extractMetadata(ctx context.Context, path string) (*metadata, error) {
	artifact, err := loader.Default.OpenFile(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("reify project: load binary metadata: %w", err)
	}
	defer artifact.Close()
	if artifact.Image == nil {
		return nil, fmt.Errorf("reify project: %s has no image metadata", path)
	}
	image := artifact.Image
	hints := core.BoundaryHints{}
	if artifact.Hints != nil {
		hints = *artifact.Hints
	}

	meta := &metadata{}
	entry := uint64(0)
	if image.Entry != nil {
		entry = *image.Entry
	}
	meta.binary = BinaryInfo{
		Filename:        filepath.Base(path),
		SourcePath:      path,
		Format:          string(artifact.Format),
		Kind:            string(artifact.Kind),
		Architecture:    string(artifact.Target.Architecture),
		OS:              string(artifact.Target.OS),
		Bits:            artifact.Target.Bits,
		ByteOrder:       string(artifact.Target.ByteOrder),
		ObjectType:      image.ObjectType,
		ImageBase:       image.Base,
		EntryAddress:    entry,
		HasEntry:        image.Entry != nil,
		SectionCount:    int64(len(image.Sections)),
		SymbolCount:     int64(len(image.Symbols)),
		RelocationCount: int64(len(image.Relocations)),
	}

	for _, section := range image.Sections {
		meta.sections = append(meta.sections, Section{
			Name:           section.Name,
			FileOffset:     section.FileOffset,
			FileSize:       section.FileSize,
			VirtualAddress: section.VirtualAddress,
			MemorySize:     section.MemorySize,
			Flags:          section.Flags,
			Writable:       section.Writable,
			Executable:     sectionIsExecutable(hints.ExecSections, section),
		})
	}

	for _, sym := range image.Symbols {
		row := Symbol{
			Name:       sym.Name,
			Mangled:    sym.Mangled,
			Address:    sym.Address,
			Size:       sym.Size,
			Kind:       string(sym.Kind),
			Imported:   sym.Imported,
			Library:    sym.Library,
			Source:     sym.Source,
			Convention: string(sym.Convention),
		}
		if sym.Identity != nil {
			identity, err := json.Marshal(sym.Identity)
			if err != nil {
				return nil, fmt.Errorf("reify project: encode symbol identity: %w", err)
			}
			row.Identity = string(identity)
		}
		meta.symbols = append(meta.symbols, row)
	}

	meta.functions = buildFunctions(image, artifact.Target.Architecture, entry)
	// Symbols are not the only boundary source. A stripped ELF keeps its
	// .eh_frame FDEs, and a PE keeps .pdata; Discover reads both. Merge them
	// so `project analyze --func 0x...` can reach a function that has no
	// dynamic symbol.
	if boundaries, _, discoverErr := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll()); discoverErr == nil {
		meta.functions = mergeBoundaryFunctions(meta.functions, boundaries, image, artifact.Target.Architecture)
	} else if err := ctx.Err(); err != nil {
		return nil, err
	}
	meta.binary.FunctionCount = int64(len(meta.functions))

	for _, relocation := range image.Relocations {
		meta.relocations = append(meta.relocations, Relocation{
			Address: relocation.Address,
			Value:   relocation.Value,
			Symbol:  relocation.Symbol,
		})
	}
	return meta, nil
}

func sectionIsExecutable(regions []core.Region, section core.Section) bool {
	if section.FileSize == 0 {
		return false
	}
	start := section.VirtualAddress
	end := start + section.FileSize
	for _, region := range regions {
		if start < region.Address+region.Size && region.Address < end {
			return true
		}
	}
	return false
}

type candidate struct {
	symbol.Symbol
	score int
}

// normalizeFunctionAddress clears the ARM Thumb interworking bit (bit 0) so
// Thumb symbol entries (which keep st_value bit 0 set in ELF) align with the
// even instruction addresses returned by boundary discovery.
func normalizeFunctionAddress(arch core.Architecture, address uint64) uint64 {
	if arch == core.ArchARM {
		return address &^ 1
	}
	return address
}

// buildFunctions turns symbol-table entries into function boundaries. It only
// reads existing metadata: sizes come from the symbol, the next boundary, or
// the containing section, and are clamped to file-backed bytes.
func buildFunctions(image *core.Image, arch core.Architecture, entry uint64) []Function {
	byAddress := make(map[uint64]candidate)
	for _, sym := range image.Symbols {
		if sym.Kind != symbol.SymbolFunction || sym.Imported {
			continue
		}
		address := normalizeFunctionAddress(arch, sym.Address)
		if address == 0 && image.Base != 0 {
			// A zero address in a linked image is "no address", not a
			// function at the image base.
			continue
		}
		score := 0
		if sym.Size > 0 {
			score += 8
		}
		if sym.Source != "" {
			score += 4
		}
		if sym.Mangled != "" {
			score += 1
		}
		current, exists := byAddress[address]
		if !exists || score > current.score {
			byAddress[address] = candidate{Symbol: sym, score: score}
		}
	}

	addresses := make([]uint64, 0, len(byAddress))
	for address := range byAddress {
		addresses = append(addresses, address)
	}
	slices.Sort(addresses)

	nextAddress := func(index int) (uint64, bool) {
		if index+1 >= len(addresses) {
			return 0, false
		}
		return addresses[index+1], true
	}

	functions := make([]Function, 0, len(addresses))
	for index, address := range addresses {
		sym := byAddress[address].Symbol
		size := sym.Size
		if size == 0 {
			if next, ok := nextAddress(index); ok && next > address {
				size = next - address
			}
		}
		size = clampToSection(image, address, size)
		if size < MinFunctionBytes {
			continue
		}
		functions = append(functions, Function{
			Name:         sym.Name,
			Mangled:      sym.Mangled,
			Address:      address,
			Size:         size,
			Boundary:     "symbol",
			SymbolSource: sym.Source,
			SelectedBy:   "symbol",
		})
	}

	normalizedEntry := normalizeFunctionAddress(arch, entry)
	if normalizedEntry != 0 {
		if _, exists := byAddress[normalizedEntry]; !exists {
			size := clampToSection(image, normalizedEntry, 0)
			if size >= MinFunctionBytes {
				functions = append(functions, Function{
					Name:       "entry",
					Address:    normalizedEntry,
					Size:       size,
					Boundary:   "entry",
					SelectedBy: "entry",
				})
				sortFunctions(functions)
			}
		}
	}
	return functions
}

// mergeBoundaryFunctions adds metadata-discovered boundaries that the symbol
// table did not provide. Symbol rows keep their names and win on an address
// collision; a boundary row carries the decoder source in Boundary.
func mergeBoundaryFunctions(functions []Function, boundaries []core.FunctionBoundary, image *core.Image, arch core.Architecture) []Function {
	seen := make(map[uint64]struct{}, len(functions))
	for _, function := range functions {
		seen[function.Address] = struct{}{}
	}
	for _, boundary := range boundaries {
		address := normalizeFunctionAddress(arch, boundary.Address)
		if address == 0 {
			continue
		}
		if _, exists := seen[address]; exists {
			continue
		}
		size := clampToSection(image, address, boundary.Size)
		if size < MinFunctionBytes {
			continue
		}
		name := boundary.Name
		if name == "" {
			name = fmt.Sprintf("sub_0x%x", address)
		}
		functions = append(functions, Function{
			Name:       name,
			Address:    address,
			Size:       size,
			Boundary:   string(boundary.Source),
			SelectedBy: "boundary",
		})
		seen[address] = struct{}{}
	}
	sortFunctions(functions)
	return functions
}

// clampToSection limits size to the file-backed bytes that follow address. A
// zero size means "the rest of the section", bounded by MaxFunctionBytes.
func clampToSection(image *core.Image, address, size uint64) uint64 {
	end, ok := fileBackedEnd(image, address)
	if !ok {
		return 0
	}
	available := end - address
	if size == 0 || size > available {
		size = available
	}
	if size > MaxFunctionBytes {
		size = MaxFunctionBytes
	}
	return size
}

func fileBackedEnd(image *core.Image, address uint64) (uint64, bool) {
	if image == nil {
		return 0, false
	}
	for index := range image.Sections {
		section := &image.Sections[index]
		if address < section.VirtualAddress {
			continue
		}
		delta := address - section.VirtualAddress
		if delta >= section.FileSize {
			continue
		}
		return section.VirtualAddress + section.FileSize, true
	}
	return 0, false
}

func sortFunctions(functions []Function) {
	sort.Slice(functions, func(i, j int) bool {
		return functions[i].Address < functions[j].Address
	})
}

func writeBaseMetadata(ctx context.Context, db *sql.DB, meta *metadata, path string, size int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reify project: begin import: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM binaries`); err != nil {
		return fmt.Errorf("reify project: clear base layer: %w", err)
	}
	// Bulk-load the base tables first and build the lookup indexes once. On a
	// 143k-symbol binary the per-row index maintenance is several seconds.
	if err := setBaseIndexes(ctx, tx, false); err != nil {
		return err
	}

	now := nowMillis()
	var entry any
	if meta.binary.HasEntry {
		entry = int64(meta.binary.EntryAddress)
	}
	mtimeNS, sample, err := sourceFingerprint(path, size)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO binaries
		(sha256, filename, source_path, source_size, source_mtime_ns, source_sample_sha256,
		 format, kind, architecture, os, bits, byte_order, object_type, image_base,
		 entry_address, imported_at, import_millis, section_count, symbol_count, function_count, relocation_count)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		meta.binary.SHA256, filepath.Base(path), path, size, mtimeNS, sample,
		meta.binary.Format, meta.binary.Kind, meta.binary.Architecture,
		meta.binary.OS, meta.binary.Bits, meta.binary.ByteOrder, meta.binary.ObjectType, int64(meta.binary.ImageBase), entry, now, 0,
		len(meta.sections), len(meta.symbols), len(meta.functions), len(meta.relocations))
	if err != nil {
		return fmt.Errorf("reify project: insert binary: %w", err)
	}
	binaryID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("reify project: binary id: %w", err)
	}

	sectionStmt, err := tx.PrepareContext(ctx, `INSERT INTO sections
		(binary_id, name, file_offset, file_size, virtual_address, memory_size, flags, writable, executable)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare sections: %w", err)
	}
	defer sectionStmt.Close()
	for _, section := range meta.sections {
		if _, err := sectionStmt.ExecContext(ctx, binaryID, section.Name, int64(section.FileOffset), int64(section.FileSize),
			int64(section.VirtualAddress), int64(section.MemorySize), int64(section.Flags), boolToInt(section.Writable), boolToInt(section.Executable)); err != nil {
			return fmt.Errorf("reify project: insert section %s: %w", section.Name, err)
		}
	}

	symbolStmt, err := tx.PrepareContext(ctx, `INSERT INTO symbols
		(binary_id, name, mangled, address, size, kind, imported, library, source, convention, identity)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare symbols: %w", err)
	}
	defer symbolStmt.Close()
	for _, entry := range meta.symbols {
		if _, err := symbolStmt.ExecContext(ctx, binaryID, entry.Name, entry.Mangled, int64(entry.Address), int64(entry.Size),
			entry.Kind, boolToInt(entry.Imported), entry.Library, entry.Source, entry.Convention, entry.Identity); err != nil {
			return fmt.Errorf("reify project: insert symbol %s: %w", entry.Name, err)
		}
	}

	functionStmt, err := tx.PrepareContext(ctx, `INSERT INTO functions
		(binary_id, name, mangled, address, size, boundary, symbol_source, selected_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare functions: %w", err)
	}
	defer functionStmt.Close()
	for _, function := range meta.functions {
		if _, err := functionStmt.ExecContext(ctx, binaryID, function.Name, function.Mangled, int64(function.Address), int64(function.Size),
			function.Boundary, function.SymbolSource, function.SelectedBy); err != nil {
			return fmt.Errorf("reify project: insert function %s: %w", function.Name, err)
		}
	}

	relocationStmt, err := tx.PrepareContext(ctx, `INSERT INTO relocations (binary_id, address, value, symbol) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare relocations: %w", err)
	}
	defer relocationStmt.Close()
	for _, relocation := range meta.relocations {
		if _, err := relocationStmt.ExecContext(ctx, binaryID, int64(relocation.Address), int64(relocation.Value), relocation.Symbol); err != nil {
			return fmt.Errorf("reify project: insert relocation at 0x%x: %w", relocation.Address, err)
		}
	}

	if err := setBaseIndexes(ctx, tx, true); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit import: %w", err)
	}
	return nil
}

func setBaseIndexes(ctx context.Context, tx *sql.Tx, create bool) error {
	statements := []string{
		`idx_symbols_name`, `idx_symbols_mangled`, `idx_symbols_address`, `idx_symbols_kind`,
		`idx_symbols_name_order`, `idx_symbols_mangled_order`,
		`idx_functions_address`, `idx_functions_name`, `idx_functions_mangled`,
	}
	for _, name := range statements {
		statement := `DROP INDEX IF EXISTS ` + name
		if create {
			statement = indexDefinition(name)
			if statement == "" {
				continue
			}
			statement = `CREATE INDEX IF NOT EXISTS ` + statement
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("reify project: rebuild base index %s: %w", name, err)
		}
	}
	return nil
}

func indexDefinition(name string) string {
	switch name {
	case "idx_symbols_name":
		return `idx_symbols_name ON symbols(binary_id, name)`
	case "idx_symbols_mangled":
		return `idx_symbols_mangled ON symbols(binary_id, mangled)`
	case "idx_symbols_address":
		return `idx_symbols_address ON symbols(binary_id, address)`
	case "idx_symbols_kind":
		return `idx_symbols_kind ON symbols(binary_id, kind, imported)`
	case "idx_symbols_name_order":
		return `idx_symbols_name_order ON symbols(binary_id, name, imported, id)`
	case "idx_symbols_mangled_order":
		return `idx_symbols_mangled_order ON symbols(binary_id, mangled, imported, id)`
	case "idx_functions_address":
		return `idx_functions_address ON functions(binary_id, address)`
	case "idx_functions_name":
		return `idx_functions_name ON functions(binary_id, name)`
	case "idx_functions_mangled":
		return `idx_functions_mangled ON functions(binary_id, mangled)`
	default:
		return ""
	}
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// sqliteUint64 bridges uint64 and SQLite's signed 64-bit INTEGER storage by
// preserving bit patterns across int64 <-> uint64. Go's database/sql rejects
// uint64 values with the high bit set on write (e.g. negative relocation
// addends such as uint64(int64(-4)) or high kernel addresses) and rejects
// scanning negative int64 values into *uint64 on read.
type sqliteUint64 uint64

func (u sqliteUint64) Value() (driver.Value, error) {
	return int64(u), nil
}

func (u *sqliteUint64) Scan(src any) error {
	switch value := src.(type) {
	case nil:
		*u = 0
		return nil
	case int64:
		*u = sqliteUint64(value)
		return nil
	case uint64:
		*u = sqliteUint64(value)
		return nil
	default:
		return fmt.Errorf("reify project: cannot scan %T into uint64", src)
	}
}
