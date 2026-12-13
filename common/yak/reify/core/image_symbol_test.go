package core

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestSymbolByNamePE32LeadingUnderscoreAndStdcallFallback(t *testing.T) {
	img := &Image{
		Symbols: []symbol.Symbol{
			{Name: "_he_gcd", Address: 0x401000, Kind: symbol.SymbolFunction},
			{Name: "_main", Address: 0x401100, Kind: symbol.SymbolFunction},
			{Name: "_win_helper@8", Address: 0x401200, Kind: symbol.SymbolFunction},
			{Name: "_dup@4", Address: 0x401300, Kind: symbol.SymbolFunction},
			{Name: "_dup@8", Address: 0x401400, Kind: symbol.SymbolFunction},
			{Name: "exact", Address: 0x401500, Kind: symbol.SymbolFunction},
			{Name: "_exact", Address: 0x401600, Kind: symbol.SymbolFunction},
		},
	}

	if got, ok := img.SymbolByName("he_gcd"); !ok || got.Address != 0x401000 {
		t.Fatalf("SymbolByName(he_gcd) = (%+v, %v), want _he_gcd@0x401000", got, ok)
	}
	if got, ok := img.SymbolByName("main"); !ok || got.Address != 0x401100 {
		t.Fatalf("SymbolByName(main) = (%+v, %v), want _main@0x401100", got, ok)
	}
	if got, ok := img.SymbolByName("win_helper"); !ok || got.Address != 0x401200 {
		t.Fatalf("SymbolByName(win_helper) = (%+v, %v), want _win_helper@8@0x401200", got, ok)
	}
	// Ambiguous stdcall must not guess.
	if _, ok := img.SymbolByName("dup"); ok {
		t.Fatalf("SymbolByName(dup) unexpectedly matched ambiguous stdcall symbols")
	}
	// Exact match always wins over leading-underscore fallback.
	if got, ok := img.SymbolByName("exact"); !ok || got.Address != 0x401500 {
		t.Fatalf("SymbolByName(exact) = (%+v, %v), want exact@0x401500", got, ok)
	}
	// Underscore-prefixed query must not double-prefix.
	if _, ok := img.SymbolByName("_missing"); ok {
		t.Fatalf("SymbolByName(_missing) unexpectedly matched")
	}
}
