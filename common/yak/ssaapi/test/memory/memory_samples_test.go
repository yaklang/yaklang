// Memory tests: sample inventory and normal/error pairing.

package memtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSamplePairsExist(t *testing.T) {
	pairs := [][2]string{
		{"c/samples/error-memory-leak.c", "c/samples/normal-memory-leak.c"},
		{"c/samples/error-double-free.c", "c/samples/normal-double-free.c"},
		{"c/samples/error-use-after-free.c", "c/samples/normal-use-after-free.c"},
		{"java/samples/error-uninitialized-read.java", "java/samples/normal-uninitialized-read.java"},
		{"c/samples/error-out-of-bounds-read.c", "c/samples/normal-out-of-bounds-read.c"},
		{"c/samples/error-out-of-bounds-write.c", "c/samples/normal-out-of-bounds-write.c"},
		{"c/samples/error-release-after-return.c", "c/samples/normal-release-after-return.c"},
		{"rust/samples/error-ownership-move.rs", "rust/samples/normal-ownership-move-basic.rs"},
		{"rust/samples/error-drop-use-after-drop.rs", "rust/samples/normal-drop-use-after-drop.rs"},
		{"c/samples/error-refcount.c", "c/samples/normal-refcount.c"},
		{"golang/samples/error-out-of-bounds-read.go", "golang/samples/normal-out-of-bounds-read.go"},
		{"golang/samples/error-out-of-bounds-write.go", "golang/samples/normal-out-of-bounds-write.go"},
		{"java/samples/error-out-of-bounds-read.java", "java/samples/normal-out-of-bounds-read.java"},
		{"java/samples/error-refcount.java", "java/samples/normal-refcount.java"},
		{"java/samples/error-resource-leak.java", "java/samples/normal-resource-leak.java"},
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
