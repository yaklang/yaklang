package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestHighBitUint64MetadataRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "kernel_mod.ko")
	content := []byte("synthetic relocatable object payload for uint64 round-trip")
	if err := os.WriteFile(sourcePath, content, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	digest, size, err := HashFile(sourcePath)
	if err != nil {
		t.Fatalf("hash fixture: %v", err)
	}
	dbPath := filepath.Join(dir, digest+".sqlite")
	writer, err := createDatabase(dbPath, false)
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	defer writer.Close()

	const (
		neg4      = ^uint64(3) // uint64(int64(-4))
		allOnes   = ^uint64(0) // uint64(int64(-1))
		msbOnly   = uint64(1) << 63
		kernBase  = uint64(0xffffffff81000000)
		kernEntry = uint64(0xffffffff81000100)
		kernFunc  = uint64(0xffffffff81000200)
		kernFlags = uint64(0x8000000000000006)
	)

	meta := &metadata{
		binary: BinaryInfo{
			SHA256:       digest,
			Filename:     filepath.Base(sourcePath),
			SourcePath:   sourcePath,
			Format:       "ELF",
			Kind:         "object",
			Architecture: "arm",
			OS:           "linux",
			Bits:         32,
			ByteOrder:    "little",
			ObjectType:   "ET_REL",
			ImageBase:    kernBase,
			EntryAddress: kernEntry,
			HasEntry:     true,
		},
		sections: []Section{
			{
				Name:           ".text",
				FileOffset:     0x40,
				FileSize:       0x1000,
				VirtualAddress: kernBase,
				MemorySize:     0x1000,
				Flags:          kernFlags,
				Executable:     true,
			},
		},
		symbols: []Symbol{
			{
				Name:    "kern_entry",
				Address: kernFunc,
				Size:    0x40,
				Kind:    "function",
				Source:  "symtab",
			},
		},
		functions: []Function{
			{
				Name:         "kern_entry",
				Address:      kernFunc,
				Size:         0x40,
				Boundary:     "symbol",
				SymbolSource: "symtab",
				SelectedBy:   "symbol",
			},
		},
		relocations: []Relocation{
			{Address: 0x10134, Value: neg4, Symbol: "printk"},
			{Address: kernFunc + 4, Value: allOnes, Symbol: "kfree"},
			{Address: msbOnly, Value: msbOnly, Symbol: "high_bit"},
		},
	}

	if err := writeBaseMetadata(ctx, writer, meta, sourcePath, size); err != nil {
		t.Fatalf("writeBaseMetadata with high-bit uint64: %v", err)
	}
	if err := upsertProjectInfo(ctx, writer, digest, newOptions()); err != nil {
		t.Fatalf("upsertProjectInfo: %v", err)
	}

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	proj, err := store.OpenID(ctx, digest)
	if err != nil {
		t.Fatalf("open project: %v", err)
	}
	defer proj.Close()

	gotBinary := proj.Binary()
	if gotBinary.ImageBase != kernBase {
		t.Fatalf("ImageBase = 0x%x, want 0x%x", gotBinary.ImageBase, kernBase)
	}
	if !gotBinary.HasEntry || gotBinary.EntryAddress != kernEntry {
		t.Fatalf("EntryAddress = (%v, 0x%x), want (true, 0x%x)", gotBinary.HasEntry, gotBinary.EntryAddress, kernEntry)
	}

	sections, err := proj.Sections(ctx)
	if err != nil {
		t.Fatalf("Sections: %v", err)
	}
	if len(sections) != 1 || sections[0].VirtualAddress != kernBase || sections[0].Flags != kernFlags {
		t.Fatalf("Sections = %+v", sections)
	}

	syms, err := proj.Symbols(ctx, SymbolQuery{MinAddress: kernBase, MaxAddress: kernFunc, Limit: 10})
	if err != nil {
		t.Fatalf("Symbols: %v", err)
	}
	if len(syms.Items) != 1 || syms.Items[0].Address != kernFunc {
		t.Fatalf("Symbols = %+v", syms.Items)
	}

	resolvedSym, err := proj.ResolveSymbol(ctx, "0xffffffff81000200")
	if err != nil || resolvedSym.Address != kernFunc {
		t.Fatalf("ResolveSymbol = (%+v, %v), want address 0x%x", resolvedSym, err, kernFunc)
	}

	fns, err := proj.Functions(ctx, FunctionQuery{MinAddress: kernBase, MaxAddress: kernFunc, Limit: 10})
	if err != nil {
		t.Fatalf("Functions: %v", err)
	}
	if len(fns.Items) != 1 || fns.Items[0].Address != kernFunc {
		t.Fatalf("Functions = %+v", fns.Items)
	}

	resolvedFn, err := proj.ResolveFunction(ctx, "0xffffffff81000210")
	if err != nil || resolvedFn.Address != kernFunc {
		t.Fatalf("ResolveFunction = (%+v, %v), want address 0x%x", resolvedFn, err, kernFunc)
	}

	relocs, err := proj.Relocations(ctx, 10, "")
	if err != nil {
		t.Fatalf("Relocations: %v", err)
	}
	if len(relocs.Items) != 3 {
		t.Fatalf("len(Relocations) = %d, want 3", len(relocs.Items))
	}
	wantRelocs := []struct {
		addr  uint64
		value uint64
		sym   string
	}{
		{0x10134, neg4, "printk"},
		{kernFunc + 4, allOnes, "kfree"},
		{msbOnly, msbOnly, "high_bit"},
	}
	for i, want := range wantRelocs {
		got := relocs.Items[i]
		if got.Address != want.addr || got.Value != want.value || got.Symbol != want.sym {
			t.Fatalf("reloc[%d] = (0x%x, 0x%x, %q), want (0x%x, 0x%x, %q)",
				i, got.Address, got.Value, got.Symbol, want.addr, want.value, want.sym)
		}
	}
}
