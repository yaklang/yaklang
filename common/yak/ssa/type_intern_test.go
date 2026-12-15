package ssa

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Equal types must share one id. Before interning, every created primitive got
// its own id: Hue stored 3.47M type ids for 106K distinct bodies, and the top
// duplicates were string (1.39M ids), number (888K) and any (421K).
func TestTypeStoreInternsEqualTypes(t *testing.T) {
	db, store := newTypeSnapshotStore(t, "intern")
	first := CreateStringType()
	first.AddFullTypeName("pkg.Str")
	second := CreateStringType()
	second.AddFullTypeName("pkg.Str")

	store.remember(first)
	store.remember(second)

	require.Greater(t, first.GetId(), int64(0))
	require.Equal(t, first.GetId(), second.GetId(), "equal types must reuse one id")
	require.Equal(t, 1, store.resident.Count(), "only the canonical object stays resident")
	require.NoError(t, store.flush())

	var rows int64
	require.NoError(t, db.Model(&ssadb.IrType{}).Count(&rows).Error)
	require.Equal(t, int64(1), rows)
}

func TestTypeStoreKeepsDifferentBodiesOnDifferentIDs(t *testing.T) {
	_, store := newTypeSnapshotStore(t, "intern-diff")
	number, text := CreateNumberType(), CreateStringType()
	store.remember(number)
	store.remember(text)
	require.NotEqual(t, number.GetId(), text.GetId())
}

// Blueprints are excluded: a class gains parents, interfaces and a container
// after its first reference, so two classes that start equal must keep
// separate ids.
func TestTypeStoreDoesNotInternBlueprints(t *testing.T) {
	_, store := newTypeSnapshotStore(t, "intern-blueprint")
	first, second := NewBlueprint("Same"), NewBlueprint("Same")
	store.remember(first)
	store.remember(second)
	require.NotEqual(t, first.GetId(), second.GetId(), "blueprints must keep independent identities")
	require.Equal(t, 2, store.resident.Count())
}

// The interning map is shared by parallel compile units, so the same body
// created by several goroutines must still resolve to one id.
func TestTypeStoreInternsConcurrently(t *testing.T) {
	_, store := newTypeSnapshotStore(t, "intern-parallel")
	const workers = 32
	ids := make([]int64, workers)
	var start, wg sync.WaitGroup
	start.Add(1)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			start.Wait()
			typ := CreateStringType()
			typ.AddFullTypeName("pkg.Str")
			ids[i] = store.remember(typ).GetId()
		}(i)
	}
	start.Done()
	wg.Wait()

	for i, id := range ids {
		require.Equal(t, ids[0], id, "worker %d saw a different id", i)
	}
	require.Equal(t, 1, store.resident.Count())
}

// A type that already carries an id keeps it. That id may already be
// referenced by persisted instructions, so rewriting it to a shared id would
// break those rows.
func TestTypeStoreKeepsPreassignedID(t *testing.T) {
	db, store := newTypeSnapshotStore(t, "preassigned")
	first := CreateStringType()
	store.remember(first)
	require.NoError(t, store.flush())
	assigned := first.GetId()

	imported := CreateStringType()
	imported.SetId(assigned + 41)
	store.remember(imported)
	require.Equal(t, assigned+41, imported.GetId(), "an assigned id is never rewritten")
	require.NoError(t, store.flush())

	require.Equal(t, int64(2), countIrTypeRowsForProgram(t, db, "preassigned"),
		"two ids that already exist cannot be merged after the fact")
}

// The other order is the one that used to leak a duplicate row: a shared
// global such as defaultAnyType arrives already numbered, then a fresh equal
// type is created. The numbered body must still teach the intern table.
func TestTypeStoreAdoptsNumberedTypeForLaterMatches(t *testing.T) {
	db, store := newTypeSnapshotStore(t, "numbered-first")
	preset := CreateAnyType()
	preset.SetId(1)
	store.remember(preset)

	fresh := CreateAnyType()
	store.remember(fresh)
	require.Equal(t, int64(1), preset.GetId(), "a preset id is never rewritten")
	require.Equal(t, int64(1), fresh.GetId(), "a later equal type must reuse the preset id")
	require.NoError(t, store.flush())
	require.Equal(t, int64(1), countIrTypeRowsForProgram(t, db, "numbered-first"))
}

// remember runs on every SetType, and most of those types already carry an id.
// Adopting such a type must cost one map lookup after the first time, not a
// snapshot per call.
func BenchmarkTypeRememberNumbered(b *testing.B) {
	store := &typeStore{
		mode:        ProgramCacheDBWrite,
		programName: "bench",
		nextID:      newTestTypeStore().nextID,
		resident:    utils.NewSafeMapWithKey[int64, Type](),
	}
	typ := CreateStringType()
	typ.SetId(1)
	store.remember(typ)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		store.remember(typ)
	}
}

// A function type is filled in place by Finish() after its first use: it
// starts as "() -> " and later becomes "(number) -> any". Sharing an id at the
// empty stage would bind unrelated signatures to one row, so function types
// must never intern. Probing a real compile showed 176 such rewrites, 55 of
// them after another type had already reused the id.
func TestTypeStoreDoesNotInternFunctionTypes(t *testing.T) {
	_, store := newTypeSnapshotStore(t, "intern-func")
	first := NewFunctionType("", nil, nil, false)
	second := NewFunctionType("", nil, nil, false)
	store.remember(first)
	store.remember(second)
	require.NotEqual(t, first.GetId(), second.GetId())
	require.Equal(t, 2, store.resident.Count())

	// The bodies diverge after the ids were handed out; each keeps its own.
	first.ReturnType, second.ReturnType = CreateNumberType(), CreateStringType()
	require.NotEqual(t, first.GetId(), second.GetId())
	require.NotEqual(t, first.String(), second.String())
}

// Slice and map wrappers are rewritten too: coverType copies FieldType/KeyTyp
// in, ApplyGenericType substitutes type parameters, and a slice that becomes
// []byte is replaced wholesale. Two equal-looking wrappers can therefore stop
// being equal, so they must not share an id.
func TestTypeStoreDoesNotInternSliceOrMapWrappers(t *testing.T) {
	_, store := newTypeSnapshotStore(t, "intern-wrapper")
	sliceA, sliceB := NewSliceType(CreateAnyType()), NewSliceType(CreateAnyType())
	store.remember(sliceA)
	store.remember(sliceB)
	require.NotEqual(t, sliceA.GetId(), sliceB.GetId(), "slice wrappers are mutated after construction")

	sliceA.FieldType = CreateStringType()
	require.NotEqual(t, sliceA.String(), sliceB.String())

	mapA, mapB := NewMapType(CreateStringType(), CreateAnyType()), NewMapType(CreateStringType(), CreateAnyType())
	store.remember(mapA)
	store.remember(mapB)
	require.NotEqual(t, mapA.GetId(), mapB.GetId(), "map wrappers are mutated after construction")
}

func TestTypeStoreKeepsWrapperTargets(t *testing.T) {
	for _, wrapper := range []func(Type) *ObjectType{
		func(elem Type) *ObjectType { p := NewPointerType(); p.FieldType = elem; return p },
		NewSliceType,
		func(elem Type) *ObjectType { return NewMapType(CreateStringType(), elem) },
	} {
		_, store := newTypeSnapshotStore(t, "wrapper")
		left, right := wrapper(CreateStringType()), wrapper(CreateNumberType())
		left.SetName("Reference")
		right.SetName("Reference")
		store.remember(left)
		store.remember(right)
		require.NotEqual(t, left.GetId(), right.GetId())
		loaded, ok := store.get(left.GetId())
		require.True(t, ok)
		require.Equal(t, StringTypeKind, loaded.(*ObjectType).FieldType.GetTypeKind())
	}
}

func TestNumericCastTypeRoundTrip(t *testing.T) {
	db, store := newTypeSnapshotStore(t, "cast")
	f, i := CreateFloatType(), CreateNumberType()
	store.remember(f)
	store.remember(i)
	require.NotEqual(t, f.GetId(), i.GetId())
	same := CreateFloatType()
	store.remember(same)
	require.Equal(t, f.GetId(), same.GetId())
	require.NoError(t, store.flush())
	for _, typ := range []Type{i, f} {
		row := ssadb.GetIrTypeItemById(db, "cast", typ.GetId())
		require.NotNil(t, row)
		got := typeFromIrType(store, row)
		require.Equal(t, NumberTypeKind, got.GetTypeKind())
		require.Equal(t, typ == f, got.(*BasicType).IsFloatCastType())
	}
}

func TestPhiInputTypeStableAcrossStores(t *testing.T) {
	for _, mode := range []ProgramCacheKind{ProgramCacheMemory, ProgramCacheDBWrite} {
		_, store := newTypeSnapshotStore(t, "join")
		store.mode = mode
		join := func(types ...Type) Type {
			var inputs []Value
			for _, typ := range types {
				store.remember(typ)
				live, ok := store.get(typ.GetId())
				require.True(t, ok)
				inputs = append(inputs, typedPhiInput{typ: live})
			}
			return phiInputType(inputs)
		}
		require.Equal(t, AnyTypeKind, join(CreateAnyType(), CreateAnyType()).GetTypeKind())
		require.Equal(t, StringTypeKind, join(CreateStringType(), CreateAnyType(), CreateStringType()).GetTypeKind())
		require.Equal(t, "number|string", join(CreateNumberType(), CreateStringType(), CreateNumberType()).String())
		require.Equal(t, "string|number", join(CreateStringType(), CreateNumberType(), CreateStringType()).String())
		left, right := CreateNumberType(), CreateNumberType()
		left.AddFullTypeName("p.Length")
		right.AddFullTypeName("p.Offset")
		require.IsType(t, &OrType{}, join(left, right))
		require.IsType(t, &OrType{}, join(CreateNumberType(), CreateFloatType()))
		require.IsType(t, &OrType{}, join(NewStructType(), NewStructType()))
	}
}

type typedPhiInput struct {
	Value
	typ Type
}

func (v typedPhiInput) GetType() Type { return v.typ }

func TestTypeStoreSeparatesNamedDeclarations(t *testing.T) {
	for _, factory := range []func() *ObjectType{NewObjectType, NewStructType} {
		for _, late := range []bool{false, true} {
			_, store := newTypeSnapshotStore(t, "declared-methods")
			left, right := factory(), factory()
			left.SetName("Record")
			right.SetName("Record")
			leftMethod := NewFunctionWithType("Read", nil)
			rightMethod := NewFunctionWithType("Read", nil)
			add := func() {
				left.AddMethod("Read", leftMethod)
				right.AddMethod("Read", rightMethod)
				right.AddMethod("Other", rightMethod)
			}
			if !late {
				add()
			}
			store.remember(left)
			store.remember(right)
			if late {
				add()
			}
			require.NotEqual(t, left.GetId(), right.GetId())
			id := left.GetId()
			store.remember(left)
			require.Equal(t, id, left.GetId())
			require.NoError(t, store.flush())
			a, ok := store.get(id)
			require.True(t, ok)
			b, ok := store.get(right.GetId())
			require.True(t, ok)
			require.Same(t, leftMethod, a.GetMethod()["Read"])
			require.Same(t, rightMethod, b.GetMethod()["Read"])
			require.NotContains(t, a.GetMethod(), "Other")
		}
	}
}

func TestPrimitiveReturnTypeAcrossStores(t *testing.T) {
	for _, mode := range []ProgramCacheKind{ProgramCacheMemory, ProgramCacheDBWrite} {
		_, store := newTypeSnapshotStore(t, "return")
		store.mode = mode
		load := func(x Type) Type {
			store.remember(x)
			value, ok := store.get(x.GetId())
			require.True(t, ok)
			return value
		}
		for _, factory := range []func() Type{CreateNullType, CreateStringType, CreateNumberType} {
			require.True(t, sameReturnType(load(factory()), load(factory())))
		}
		a, b := CreateNumberType(), CreateNumberType()
		a.AddFullTypeName("unit.Length")
		b.AddFullTypeName("unit.Offset")
		require.False(t, sameReturnType(load(a), load(b)))
		require.False(t, sameReturnType(load(CreateNumberType()), load(CreateFloatType())))
		require.False(t, sameReturnType(load(NewStructType()), load(NewStructType())))
	}
}
