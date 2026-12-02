package yakit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadLargePayloadFileLineWithCallBack(t *testing.T) {
	lines := []string{"duplicate", "", "duplicate"}
	for i := 0; i < 64; i++ {
		lines = append(lines, fmt.Sprintf("%d-%s", i, strings.Repeat("x", i)))
	}
	filename := filepath.Join(t.TempDir(), "lines.txt")
	require.NoError(t, os.WriteFile(filename, []byte(strings.Join(lines, "\n")), 0600))

	var mu sync.Mutex
	var got []string
	err := ReadLargeFileLineWithCallBack(context.Background(), filename, nil, func(line string) error {
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
		return nil
	})
	require.NoError(t, err)
	require.ElementsMatch(t, lines, got)
}
