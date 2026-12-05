package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestMemFactStoreMemoryAndDatabaseRoundTrip(t *testing.T) {
	for _, mode := range []ProgramCacheKind{ProgramCacheMemory, ProgramCacheDBWrite} {
		t.Run(fmt.Sprintf("mode_%d", mode), func(t *testing.T) {
			progName := fmt.Sprintf("mem-fact-store-%d", mode)
			cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(progName))
			require.NoError(t, err)
			prog := NewProgram(cfg, mode, Application, filesys.NewVirtualFs(), "", 1)
			if mode == ProgramCacheDBWrite {
				_ = ssadb.DeleteProgramIrCode(ssadb.GetDB(), progName)
				t.Cleanup(func() {
					ssadb.DeleteProgram(ssadb.GetDB(), progName)
				})
			}

			store := prog.MemFacts()
			require.NotNil(t, store)

			// Record initial heap object and merge additional flags/size.
			store.RecordObject(ssadb.IrMemObject{
				ObjectID:  101,
				FuncID:    10,
				Kind:      int64(ssadb.MemObjectHeap),
				ConstSize: -1,
			})
			store.RecordObject(ssadb.IrMemObject{
				ObjectID:  101,
				ConstSize: 64,
				ElemSize:  4,
				TypeID:    7,
				Flags:     int64(ssadb.MemObjFlagZeroInit),
			})
			store.AddObjectFlags(101, ssadb.MemObjFlagEscapedArg)

			store.RecordOp(ssadb.IrMemOp{
				SiteID:      201,
				FuncID:      10,
				BlockID:     20,
				InstOrder:   3,
				OpKind:      int64(ssadb.MemOpFree),
				ArgOrdinal:  0,
				TargetID:    101,
				ConstOffset: 0,
				ByteWidth:   8,
			})
			store.RecordOp(ssadb.IrMemOp{
				SiteID:      202,
				FuncID:      10,
				BlockID:     20,
				InstOrder:   5,
				OpKind:      int64(ssadb.MemOpIndexAddr),
				ArgOrdinal:  0,
				TargetID:    101,
				ConstOffset: 68,
				ByteWidth:   4,
				Flags:       int64(ssadb.MemOpFlagOffsetKnown),
			})
			store.RecordAliasEdge(ssadb.IrAliasEdge{
				FuncID:      10,
				DstID:       301,
				SrcID:       101,
				EdgeKind:    int64(ssadb.AliasEdgePtrOffset),
				ConstOffset: 16,
				ByteWidth:   4,
				Flags:       int64(ssadb.AliasEdgeFlagOffsetKnown),
			})

			if mode == ProgramCacheDBWrite {
				require.NoError(t, prog.Cache.SaveToDatabase())
				require.NotEmpty(t, store.opOrdinals, "flushing must keep compiler ordinals")
				prog.Cache.CloseWithoutSave()
				require.Nil(t, store.opOrdinals, "the reader must not retain compiler ordinals")
			}

			obj, ok := store.GetObject(101)
			require.True(t, ok)
			require.EqualValues(t, 64, obj.ConstSize)
			require.EqualValues(t, 4, obj.ElemSize)
			require.EqualValues(t, ssadb.MemObjectHeap, obj.Kind)
			require.NotZero(t, obj.Flags&int64(ssadb.MemObjFlagZeroInit))
			require.NotZero(t, obj.Flags&int64(ssadb.MemObjFlagEscapedArg))

			store.AddObjectFlags(101, ssadb.MemObjFlagEscapedGlobal)
			obj, ok = store.GetObject(101)
			require.True(t, ok)
			require.NotZero(t, obj.Flags&int64(ssadb.MemObjFlagEscapedArg))
			require.NotZero(t, obj.Flags&int64(ssadb.MemObjFlagEscapedGlobal))

			heapObjs := store.ObjectsByKind(ssadb.MemObjectHeap)
			require.Len(t, heapObjs, 1)
			require.EqualValues(t, 101, heapObjs[0].ObjectID)

			freeOps := store.OpsByKinds(ssadb.MemOpFree)
			require.Len(t, freeOps, 1)
			require.EqualValues(t, 201, freeOps[0].SiteID)
			require.EqualValues(t, 3, freeOps[0].InstOrder)

			funcOps := store.OpsByFunc(10)
			require.Len(t, funcOps, 2)
			require.EqualValues(t, 201, funcOps[0].SiteID)
			require.EqualValues(t, 202, funcOps[1].SiteID)

			dstEdges := store.AliasEdgesByDst(301)
			require.Len(t, dstEdges, 1)
			require.EqualValues(t, 101, dstEdges[0].SrcID)
			require.EqualValues(t, 16, dstEdges[0].ConstOffset)

			srcEdges := store.AliasEdgesBySrc(101)
			require.Len(t, srcEdges, 1)
			require.EqualValues(t, 301, srcEdges[0].DstID)
		})
	}
}

func TestTypeByteLayoutUnionStructArrayAndDBPersistence(t *testing.T) {
	// 1. Union layout: all fields share offset 0, size is max(field.Size).
	unionTyp := NewStructType()
	unionTyp.IsUnion = true
	unionTyp.Keys = []Value{NewConst("as_int"), NewConst("as_ptr")}
	unionTyp.FieldTypes = []Type{NewBasicType(NumberTypeKind, "int32"), NewPointerType()}

	uLayout := ComputeTypeByteLayout(unionTyp)
	require.NotNil(t, uLayout)
	require.True(t, uLayout.IsUnion)
	require.EqualValues(t, 8, uLayout.ByteSize)
	require.Len(t, uLayout.Fields, 2)
	require.EqualValues(t, 0, uLayout.Fields[0].Offset)
	require.EqualValues(t, 4, uLayout.Fields[0].Size)
	require.EqualValues(t, 0, uLayout.Fields[1].Offset)
	require.EqualValues(t, 8, uLayout.Fields[1].Size)
	overlap := uLayout.OverlappingFields(0, 4)
	require.Len(t, overlap, 2, "union fields must overlap at offset 0")

	// 2. Fixed-size array layout: ElemSize * ElemCount.
	arrTyp := NewSliceType(NewBasicType(NumberTypeKind, "int32"))
	arrTyp.Len = 10
	aLayout := ComputeTypeByteLayout(arrTyp)
	require.NotNil(t, aLayout)
	require.EqualValues(t, 4, aLayout.ElemSize)
	require.EqualValues(t, 10, aLayout.ElemCount)
	require.EqualValues(t, 40, aLayout.ByteSize)
	require.EqualValues(t, 40, ComputeTypeByteWidth(arrTyp))

	// 3. Persist through typeStore -> IrType and reload into a fresh read store.
	db, writeStore := newTypeSnapshotStore(t, "layout-persist")
	unionTyp.SetId(11)
	arrTyp.SetId(12)
	writeStore.remember(unionTyp)
	writeStore.remember(arrTyp)
	require.NoError(t, writeStore.flush())

	readProg := &Program{Name: "layout-persist"}
	readStore := &typeStore{
		mode:        ProgramCacheDBRead,
		program:     readProg,
		db:          db,
		programName: "layout-persist",
		resident:    writeStore.resident,
	}
	readStore.resident.Clear()

	reloadedUnion, ok := readStore.get(11)
	require.True(t, ok)
	reloadedULayout := ComputeTypeByteLayout(reloadedUnion)
	require.NotNil(t, reloadedULayout)
	require.True(t, reloadedULayout.IsUnion)
	require.EqualValues(t, 8, reloadedULayout.ByteSize)
	require.Len(t, reloadedULayout.OverlappingFields(0, 4), 2)

	reloadedArr, ok := readStore.get(12)
	require.True(t, ok)
	require.EqualValues(t, 40, ComputeTypeByteWidth(reloadedArr))
}

func TestMemFactStoreStoreLogDedupAndRelease(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "mem-store-log", nil)
	store.RecordStore(MemStoreRecord{ObjectID: 1, Key: "x", ValueID: 10, FuncID: 2, InstOrder: 1})
	store.RecordStore(MemStoreRecord{ObjectID: 1, Key: "y", ValueID: 11, FuncID: 2, InstOrder: 2})
	store.RecordStore(MemStoreRecord{ObjectID: 1, Key: "x", ValueID: 12, FuncID: 2, InstOrder: 3})

	records := store.StoresOf(1)
	require.Len(t, records, 2)
	latest, ok := store.LatestStore(1, "x")
	require.True(t, ok)
	require.EqualValues(t, 12, latest.ValueID)
	require.Len(t, store.StoresByFunc(2), 2)

	store.TransitionToDBRead()
	require.Empty(t, store.StoresOf(1))
	require.Empty(t, store.StoresByFunc(2))
}

func TestMemFactStoreNextOpOrdinalIsSiteLocal(t *testing.T) {
	store := &MemFactStore{mode: ProgramCacheMemory}
	require.EqualValues(t, 0, store.NextOpOrdinal(301, ssadb.MemOpLoad))
	require.EqualValues(t, 1, store.NextOpOrdinal(301, ssadb.MemOpLoad))
	require.EqualValues(t, 2, store.NextOpOrdinal(301, ssadb.MemOpLoad))
	require.EqualValues(t, 0, store.NextOpOrdinal(301, ssadb.MemOpStore))
	require.EqualValues(t, 0, store.NextOpOrdinal(302, ssadb.MemOpLoad))

	store.RecordOp(ssadb.IrMemOp{
		SiteID:     301,
		OpKind:     int64(ssadb.MemOpLoad),
		ArgOrdinal: 9,
	})
	require.EqualValues(t, 10, store.NextOpOrdinal(301, ssadb.MemOpLoad))
}
