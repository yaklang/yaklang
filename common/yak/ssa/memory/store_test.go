package memory

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStoreObjectMembersAndLayout(t *testing.T) {
	store := NewStore()
	store.NewObject(1, ObjectHeap, 16, "Pair")
	layout := &Layout{Size: 16, Fields: []Field{
		{Name: "x", Offset: 0, Size: 8, TypeName: "int"},
		{Name: "y", Offset: 8, Size: 8, TypeName: "int"},
	}}
	store.SetObjectLayout(1, layout)
	store.SetTypeLayout("Pair", layout)
	store.SetMember(1, "x", 10, layout.Fields[0], true, 10)
	store.SetMember(1, "y", 11, layout.Fields[1], false, 0)

	members := store.Members(1)
	require.Len(t, members, 2)
	require.True(t, members[0].Initialized)
	require.False(t, members[1].Initialized)
	require.Equal(t, int64(8), members[1].Field.Offset)

	got, ok := store.TypeLayout("Pair")
	require.True(t, ok)
	require.Equal(t, int64(16), got.Size)

	store.SetEscape(1, EscapeArg)
	require.Equal(t, EscapeArg, store.EscapeOf(1))
}

func TestStoreAccessesByObject(t *testing.T) {
	store := NewStore()
	store.RecordAccess(Access{Kind: AccessStore, Site: 10, Place: Place{Object: 1}})
	store.RecordAccess(Access{Kind: AccessLoad, Site: 11, Place: Place{Object: 1}})
	store.RecordAccess(Access{Kind: AccessLoad, Site: 12, Place: Place{Object: 2}})

	require.Len(t, store.AccessesForObject(1), 2)
	require.Len(t, store.AccessesAtSite(11), 1)
}

func TestStoreModRef(t *testing.T) {
	store := NewStore()
	store.RecordAccess(Access{Kind: AccessStore, Place: Place{Object: 1}})
	store.RecordAccess(Access{Kind: AccessLoad, Place: Place{Object: 1}})
	store.RecordAccess(Access{Kind: AccessLoad, Place: Place{Object: 2}})

	modref := store.ModRef(1)
	require.True(t, modref.Modified)
	require.True(t, modref.Referenced)
	require.False(t, store.ModRef(2).Modified)
}
