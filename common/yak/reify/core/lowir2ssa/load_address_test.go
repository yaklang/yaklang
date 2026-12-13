package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestLoadKeepsAddressFacts(t *testing.T) {
	for _, tc := range []struct {
		op    string
		delta int64
	}{{"add", 24}, {"sub", -24}} {
		t.Run(tc.op, func(t *testing.T) {
			ir, err := lowirtext.Parse(x86Header + `function offset @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x18
  0x1002  v3:i64 = ` + tc.op + ` v1, v2
  0x1003  v4:i64 = load v3 [read_memory]
  0x1004  v5:i64 = load v3 [read_memory]
  0x1005  return v5`)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Convert(context.Background(), ir, WithMachineModel())
			if err != nil {
				t.Fatal(err)
			}
			defer result.Program.Cache.CloseWithoutSave()
			facts := result.Program.MemFacts()
			offsets := facts.OpsByKinds(ssadb.MemOpPtrOffset)
			if len(offsets) != 1 || offsets[0].ConstOffset != tc.delta {
				t.Fatalf("expected a pointer offset of %d, got %+v", tc.delta, offsets)
			}
			offset := offsets[0]
			edges := facts.AliasEdgesByDst(offset.SiteID)
			if len(edges) != 1 || edges[0].EdgeKind != int64(ssadb.AliasEdgePtrOffset) || edges[0].SrcID != offset.TargetID || edges[0].ConstOffset != tc.delta {
				t.Fatalf("missing pointer edge for %+v", offset)
			}
			loads := facts.OpsByKinds(ssadb.MemOpLoad)
			if len(loads) != 2 || loads[0].TargetID != offset.SiteID || loads[1].TargetID != offset.SiteID || loads[0].SiteID == loads[1].SiteID {
				t.Fatalf("expected two distinct loads from address %d", offset.SiteID)
			}
		})
	}
}

func TestLoadMissingAddressDiagnostics(t *testing.T) {
	ir, err := lowirtext.Parse(x86Header + `function missing @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = load v99 [read_memory]
  0x1001  return v1`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Convert(context.Background(), ir, WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer result.Program.Cache.CloseWithoutSave()
	count := 0
	for _, d := range result.Diagnostics {
		if d.Code == "lowir2ssa-missing-value" && d.Message == "value v99 is not defined" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("missing address diagnostics changed: %+v", result.Diagnostics)
	}
}
