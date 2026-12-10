package vectorstore

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSQLiteVectorStoreHNSWAddEmbeddings(t *testing.T) {
	_, store := persistTestStore(t, 3)
	require.NoError(t, store.Add(
		&Document{ID: "a", Content: "first document"}, &Document{ID: "b", Content: "second document"},
	))
	for id, content := range map[string]string{"a": "first document", "b": "second document"} {
		stored, found, err := store.Get(id)
		require.NoError(t, err)
		require.True(t, found)
		want, err := store.GetEmbedder().Embedding(content)
		require.NoError(t, err)
		require.Equal(t, content, stored.Content)
		require.Equal(t, want, stored.Embedding)
	}
}

func BenchmarkSQLiteVectorStoreHNSWAdd(b *testing.B) {
	_, store := persistTestStore(b, 1024)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		id := strconv.Itoa(i)
		if err := store.Add(&Document{ID: id, Content: "document " + id}); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	count, err := store.Count()
	require.NoError(b, err)
	require.EqualValues(b, b.N, count)
}
