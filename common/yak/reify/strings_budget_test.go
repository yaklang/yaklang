package reify

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestStringsBoundedPrefixMatchesFullScan pins the paging contract: a scan
// stopped at Need returns the same prefix a complete scan returns, and reports
// that it stopped.
func TestStringsBoundedPrefixMatchesFullScan(t *testing.T) {
	artifact, _, err := Inspect(context.Background(), "/bin/ls")
	require.NoError(t, err)
	defer artifact.Close()
	for _, encoding := range []string{"ascii", "utf16le"} {
		full := StringsFromArtifact(artifact, StringOptions{MinLen: 4, Encoding: encoding})
		if encoding == "utf16le" && len(full) == 0 {
			continue
		}
		require.NotEmpty(t, full, encoding)
		for _, need := range []int{1, 2, 7, 64, len(full) / 2, len(full)} {
			if need == 0 {
				continue
			}
			page, stopped := StringsFromArtifactContext(context.Background(), artifact,
				StringOptions{MinLen: 4, Encoding: encoding, Need: need})
			require.Len(t, page, min(need, len(full)), "encoding=%s need=%d", encoding, need)
			require.Equal(t, full[:len(page)], page, "encoding=%s need=%d", encoding, need)
			require.Equal(t, need <= len(full), stopped, "encoding=%s need=%d", encoding, need)
		}
	}
}

// TestStringRunCrossesChunkBoundary checks that a run longer than one scan
// window is returned once, with the full value and address.
func TestStringRunCrossesChunkBoundary(t *testing.T) {
	data := make([]byte, stringScanChunk+4096)
	for index := range data {
		data[index] = 'x'
	}
	data[0] = 0
	data[len(data)-1] = 0
	reader, err := core.NewByteReader("blob", bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	section := &core.Section{
		Name: ".data", FileOffset: 0, FileSize: uint64(len(data)),
		VirtualAddress: 0x1000, MemorySize: uint64(len(data)), Alloc: true,
	}
	artifact := &core.Artifact{Reader: reader, Image: &core.Image{Sections: []core.Section{*section}}}
	found, stopped := scanSectionStrings(context.Background(), artifact, section, 16, "ascii", 1, nil, 0)
	require.False(t, stopped)
	require.Len(t, found, 1)
	require.Equal(t, uint64(0x1001), found[0].Address)
	require.Equal(t, uint64(len(data)-2), found[0].Length)
	require.Equal(t, len(data)-2, len(found[0].Value))
}

// TestStringsNeedCutsBetweenRuns checks that a cap never splits a run.
func TestStringsNeedCutsBetweenRuns(t *testing.T) {
	data := []byte("first-run-value\x00second-run-value\x00third-run-value\x00")
	reader, err := core.NewByteReader("blob", bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	section := &core.Section{
		Name: ".data", FileOffset: 0, FileSize: uint64(len(data)),
		VirtualAddress: 0x2000, MemorySize: uint64(len(data)), Alloc: true,
	}
	artifact := &core.Artifact{Reader: reader, Image: &core.Image{Sections: []core.Section{*section}}}
	found, stopped := scanSectionStrings(context.Background(), artifact, section, 4, "ascii", 1, nil, 2)
	require.True(t, stopped)
	require.Len(t, found, 2)
	require.Equal(t, "first-run-value", found[0].Value)
	require.Equal(t, "second-run-value", found[1].Value)
}

// TestStringsCanceledContextReturnsPromptly checks that cancellation is
// observed between chunks instead of after the whole image.
func TestStringsCanceledContextReturnsPromptly(t *testing.T) {
	artifact, _, err := Inspect(context.Background(), "/bin/ls")
	require.NoError(t, err)
	defer artifact.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	found, stopped := StringsFromArtifactContext(ctx, artifact, StringOptions{MinLen: 4})
	require.True(t, stopped)
	require.Empty(t, found)
	require.Less(t, time.Since(started), time.Second)
}

// TestSymbolBoundariesUseLoaderMetadata checks the cheap attribution source:
// .eh_frame ranges are present, sorted, and unique by address.
func TestSymbolBoundariesUseLoaderMetadata(t *testing.T) {
	artifact, _, err := Inspect(context.Background(), "/bin/ls")
	require.NoError(t, err)
	defer artifact.Close()
	boundaries := SymbolBoundaries(artifact)
	require.NotEmpty(t, boundaries)
	sawFrame := false
	for index, boundary := range boundaries {
		if index > 0 {
			require.Less(t, boundaries[index-1].Address, boundary.Address)
		}
		if boundary.Source == core.BoundaryEHFrame {
			sawFrame = true
		}
	}
	require.True(t, sawFrame)
}
