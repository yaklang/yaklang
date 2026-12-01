package fstools

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestSystemReadImageTool(t *testing.T) {
	tools, err := CreateSystemFSTools()
	require.NoError(t, err)
	var reader *aitool.Tool
	for _, tool := range tools {
		if tool.Name == "read_image" {
			reader = tool
			break
		}
	}
	require.NotNil(t, reader)

	dir := t.TempDir()
	filename := filepath.Join(dir, "error dialog.png")
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 12, 8))))
	require.NoError(t, os.WriteFile(filename, original.Bytes(), 0600))

	result, err := reader.InvokeWithParams(aitool.InvokeParams{"file": filename})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Len(t, result.Images, 1)
	img := result.Images[0]
	require.Equal(t, "error dialog.png", img.Source.OriginalName)
	require.Equal(t, "image/png", img.MIMEType)
	require.Equal(t, 12, img.Width)
	require.Equal(t, 8, img.Height)
	data, err := img.Bytes(context.Background())
	require.NoError(t, err)
	require.Equal(t, original.Bytes(), data)
	require.Contains(t, result.Dump(), img.ID)
	require.NotContains(t, result.Dump(), base64.StdEncoding.EncodeToString(data))

	invalid := filepath.Join(dir, "not-an-image.png")
	require.NoError(t, os.WriteFile(invalid, []byte("text file"), 0600))
	for _, tc := range []struct {
		file string
		want string
	}{
		{"relative.png", "absolute file path"},
		{dir, "regular file"},
		{invalid, "invalid image header"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			result, err := reader.InvokeWithParams(aitool.InvokeParams{"file": tc.file})
			require.ErrorContains(t, err, tc.want)
			if result != nil {
				require.False(t, result.Success)
				require.Empty(t, result.Images)
			}
		})
	}
}
