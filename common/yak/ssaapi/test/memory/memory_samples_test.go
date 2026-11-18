package memory

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSamplePairsExist(t *testing.T) {
	pairs := [][2]string{
		{"c/samples/memory-leak-positive.c", "c/samples/memory-leak-negative.c"},
		{"c/samples/double-free-positive.c", "c/samples/double-free-negative.c"},
		{"c/samples/use-after-free-positive.c", "c/samples/use-after-free-negative.c"},
		{"java/samples/uninitialized-read-positive.java", "java/samples/uninitialized-read-negative.java"},
		{"c/samples/out-of-bounds-read-positive.c", "c/samples/out-of-bounds-read-negative.c"},
		{"c/samples/out-of-bounds-write-positive.c", "c/samples/out-of-bounds-write-negative.c"},
		{"c/samples/release-after-return-positive.c", "c/samples/release-after-return-negative.c"},
		{"rust/samples/ownership-move-positive.rs", "rust/samples/ownership-move-negative.rs"},
		{"rust/samples/drop-use-after-drop-positive.rs", "rust/samples/drop-use-after-drop-negative.rs"},
		{"c/samples/refcount-error-positive.c", "c/samples/refcount-error-negative.c"},
	}
	for _, pair := range pairs {
		for _, name := range pair {
			t.Run(name, func(t *testing.T) {
				info, err := os.Stat(filepath.Join(name))
				require.NoError(t, err)
				require.False(t, info.IsDir())
				data, err := os.ReadFile(name)
				require.NoError(t, err)
				require.NotEmpty(t, data)
			})
		}
	}
}
