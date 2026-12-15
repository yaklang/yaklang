package ssadb

import (
	"context"
	"fmt"
	"testing"
)

func BenchmarkConstLookup(b *testing.B) {
	db := setupA3ConstDB(b)
	const prog = "pool-query"
	const keys = 2048
	b.Cleanup(func() { DropIrConstPool(prog) })
	var rows []*IrCode
	for i := 0; i < keys*4; i++ {
		text := fmt.Sprintf("value-%04d", i%keys)
		id := InternIrConst(prog, IrConstKindString, text)
		rows = append(rows, &IrCode{CodeID: int64(i + 1), ProgramName: prog, Opcode: irCodeConstOpcode, ConstType: irCodeConstTypeNormal, ConstID: id})
		if len(rows) == 256 {
			if err := SaveIrCodeBatch(db, rows); err != nil {
				b.Fatal(err)
			}
			rows = nil
		}
	}
	DropIrConstPool(prog)
	for _, tc := range []struct {
		name    string
		mode    CompareMode
		pattern string
		count   int
	}{
		{"exact", ExactCompare, "value-0001", 4},
		{"none", RegexpCompare, "^absent", 0},
		{"few", RegexpCompare, "^value-0001$", 4},
		{"many", RegexpCompare, "^value-0", 4000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				ids, _, err := nativeGetConstIDsFromPool(context.Background(), db, prog, tc.mode, tc.pattern)
				if err != nil || len(ids) != tc.count {
					b.Fatalf("got %d, want %d: %v", len(ids), tc.count, err)
				}
			}
		})
	}
}
