package aimedia

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func noisyImage(t *testing.T, width, height int, transparent bool) *Image {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewSource(int64(width*1000 + height)))
	_, err := rng.Read(pixels.Pix)
	require.NoError(t, err)
	if transparent {
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				pixels.Set(x, y, color.RGBA{})
			}
		}
	}
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, pixels))
	img, err := FromBytes(context.Background(), raw.Bytes(), "image/png")
	require.NoError(t, err)
	return img
}

func TestDeriveWithSpecFastPathDoesNotReencode(t *testing.T) {
	ctx := context.Background()
	img, err := FromBytes(ctx, testPNG(t), "image/png")
	require.NoError(t, err)
	view, err := DeriveWithSpec(ctx, img, DeliverySpec{
		MaxLongEdge: 64,
		MaxBytes:    DefaultDeliveryMaxBytes,
		MinLongEdge: DefaultDeliveryMinLongEdge,
	})
	require.NoError(t, err)
	require.Same(t, img, view.Image, "safe small images must pass through without re-encoding")
	require.Equal(t, img.Width, view.Width)
	require.Equal(t, img.Height, view.Height)
}

func TestDeriveWithSpecCompressesNoisyImage(t *testing.T) {
	ctx := context.Background()
	img := noisyImage(t, 1024, 1024, false)
	original, err := img.Bytes(ctx)
	require.NoError(t, err)
	spec := DeliverySpec{
		MaxLongEdge: 1024,
		MaxBytes:    350 * 1024,
		MinLongEdge: 512,
	}
	view, err := DeriveWithSpec(ctx, img, spec)
	require.NoError(t, err)
	raw, err := view.Image.Bytes(ctx)
	require.NoError(t, err)
	require.LessOrEqual(t, int64(len(raw)), spec.MaxBytes)
	require.Less(t, len(raw), len(original), "byte compression must materially reduce a noisy image")
	require.LessOrEqual(t, max(view.Image.Width, view.Image.Height), spec.MaxLongEdge)
	require.Equal(t, img.Width, view.Width)
	require.Equal(t, img.Height, view.Height)
}

func TestDeriveWithSpecCompositesTransparencyOnWhite(t *testing.T) {
	ctx := context.Background()
	img := noisyImage(t, 1024, 1024, true)
	view, err := DeriveWithSpec(ctx, img, DeliverySpec{
		MaxLongEdge: 1024,
		MaxBytes:    350 * 1024,
		MinLongEdge: 512,
	})
	require.NoError(t, err)
	require.Equal(t, "image/jpeg", view.Image.MIMEType, "a transparent image too large for PNG must use the JPEG fallback")
	raw, err := view.Image.Bytes(ctx)
	require.NoError(t, err)
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	require.NoError(t, err)
	r, g, b, _ := decoded.At(4, 4).RGBA()
	require.GreaterOrEqual(t, r, uint32(0xf000))
	require.GreaterOrEqual(t, g, uint32(0xf000))
	require.GreaterOrEqual(t, b, uint32(0xf000))
}

func TestDeriveWithSpecHonorsMaxPixels(t *testing.T) {
	ctx := context.Background()
	img := noisyImage(t, 1000, 500, false)
	view, err := DeriveWithSpec(ctx, img, DeliverySpec{
		MaxLongEdge: 1000,
		MaxPixels:   100_000,
		MaxBytes:    DefaultDeliveryMaxBytes,
		MinLongEdge: 64,
	})
	require.NoError(t, err)
	require.LessOrEqual(t, int64(view.Image.Width)*int64(view.Image.Height), int64(100_000))
	require.LessOrEqual(t, max(view.Image.Width, view.Image.Height), 1000)
}

func TestDeriveWithSpecHonorsMinLongEdge(t *testing.T) {
	ctx := context.Background()
	img := noisyImage(t, 1024, 1024, false)
	view, err := DeriveWithSpec(ctx, img, DeliverySpec{
		MaxLongEdge: 1024,
		MaxBytes:    1,
		MinLongEdge: 512,
	})
	require.NoError(t, err)
	require.Equal(t, 512, max(view.Image.Width, view.Image.Height), "impossible byte targets must stop at the readable floor")
	raw, err := view.Image.Bytes(ctx)
	require.NoError(t, err)
	require.Greater(t, len(raw), 1, "the floor is a readability bound, not a promise to meet an impossible byte target")
}

func TestCatalogDeriveViewFastPathSkipsCacheDirectory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	catalog, err := OpenCatalog(root)
	require.NoError(t, err)
	img, err := FromBytes(ctx, testPNG(t), "image/png")
	require.NoError(t, err)
	resource, err := catalog.Register(ctx, "small", img)
	require.NoError(t, err)
	view, err := catalog.DeriveView(ctx, resource.Image, DeliverySpec{
		MaxLongEdge: 64,
		MaxBytes:    DefaultDeliveryMaxBytes,
		MinLongEdge: DefaultDeliveryMinLongEdge,
	})
	require.NoError(t, err)
	require.Same(t, resource.Image, view.Image)
	_, err = os.Stat(filepath.Join(root, "derived"))
	require.True(t, os.IsNotExist(err), "the fast path must not create a derived cache directory")
}

func TestCatalogDeriveViewCachesWithoutIndexPollution(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	catalog, err := OpenCatalog(root)
	require.NoError(t, err)
	require.NoError(t, catalog.BindOwner("session-a"))
	img := noisyImage(t, 800, 600, false)
	resource, err := catalog.Register(ctx, "noisy", img)
	require.NoError(t, err)
	indexBefore, err := os.ReadFile(filepath.Join(root, "index.json"))
	require.NoError(t, err)
	snapshotBefore := catalog.Snapshot()
	spec := DeliverySpec{
		MaxLongEdge: 400,
		MaxBytes:    DefaultDeliveryMaxBytes,
		MinLongEdge: 256,
	}
	first, err := catalog.DeriveView(ctx, resource.Image, spec)
	require.NoError(t, err)
	require.LessOrEqual(t, max(first.Image.Width, first.Image.Height), 400)
	require.Equal(t, resource.Image.Source, first.Image.Source)

	derivedDir := filepath.Join(root, "derived")
	entries, err := os.ReadDir(derivedDir)
	require.NoError(t, err)
	require.Len(t, entries, 2, "cache must contain the derived image and its metadata")
	var derivedPath string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			derivedPath = filepath.Join(derivedDir, entry.Name())
		}
	}
	require.NotEmpty(t, derivedPath)
	oldTime := time.Unix(1000, 0)
	require.NoError(t, os.Chtimes(derivedPath, oldTime, oldTime))

	second, err := catalog.DeriveView(ctx, resource.Image, spec)
	require.NoError(t, err)
	require.Equal(t, first.Image.SHA256, second.Image.SHA256)
	info, err := os.Stat(derivedPath)
	require.NoError(t, err)
	require.True(t, info.ModTime().Equal(oldTime), "a cache hit must not rewrite or re-encode the derived image")

	indexAfter, err := os.ReadFile(filepath.Join(root, "index.json"))
	require.NoError(t, err)
	require.Equal(t, indexBefore, indexAfter, "derived cache must not change index.json")
	require.Equal(t, snapshotBefore, catalog.Snapshot(), "derived cache must not change catalog visibility")

	fork, err := catalog.Fork(ctx, filepath.Join(t.TempDir(), "child"))
	require.NoError(t, err)
	require.Len(t, fork.Snapshot(), len(snapshotBefore))
	_, err = os.Stat(filepath.Join(fork.Root(), "derived"))
	require.True(t, os.IsNotExist(err), "fork must not copy derived cache")

	require.NoError(t, os.WriteFile(derivedPath, []byte("corrupt"), 0o600))
	repaired, err := catalog.DeriveView(ctx, resource.Image, spec)
	require.NoError(t, err)
	require.Equal(t, first.Image.SHA256, repaired.Image.SHA256, "corrupt cache entries must be rebuilt")

	require.NoError(t, os.Remove(resource.Image.Path))
	_, err = catalog.DeriveView(ctx, resource.Image, spec)
	require.ErrorContains(t, err, "unavailable", "a missing original must never be hidden by the derived cache")
}

func TestCatalogDeriveViewNilCatalogDelegates(t *testing.T) {
	ctx := context.Background()
	img, err := FromBytes(ctx, testPNG(t), "image/png")
	require.NoError(t, err)
	var catalog *Catalog
	view, err := catalog.DeriveView(ctx, img, DeliverySpec{MaxLongEdge: 64})
	require.NoError(t, err)
	require.Same(t, img, view.Image)
}
