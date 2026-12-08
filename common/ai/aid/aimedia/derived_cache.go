package aimedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
)

const derivedCacheVersion = 1

type derivedCacheMetadata struct {
	Version        int    `json:"version"`
	OriginalSHA256 string `json:"original_sha256"`
	Crop           [4]int `json:"crop"`
	MaxLongEdge    int    `json:"max_long_edge"`
	MaxPixels      int64  `json:"max_pixels"`
	MaxBytes       int64  `json:"max_bytes"`
	MinLongEdge    int    `json:"min_long_edge"`
	MIME           string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	SHA256         string `json:"sha256"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
}

// DeriveView is the content-addressed delivery cache. It never changes the
// retained original, the catalog snapshot, or index.json. A missing original
// is an error even when a derived file still exists.
func (c *Catalog) DeriveView(ctx context.Context, original *Image, spec DeliverySpec) (*View, error) {
	if c == nil {
		return DeriveWithSpec(ctx, original, spec)
	}
	if ctx == nil {
		return nil, fmt.Errorf("image input context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := verifyDeliveryOriginal(original); err != nil {
		return nil, err
	}
	crop, bounds, width, height, err := deliveryGeometry(original, spec)
	if err != nil {
		return nil, err
	}
	if deliveryFastPath(original, crop, bounds, width, height, spec) {
		return &View{Image: original, Width: crop.Dx(), Height: crop.Dy()}, nil
	}
	key := derivedCacheKey(original, crop, spec)
	dir := filepath.Join(c.root, "derived")
	if view, err := loadDerivedCache(ctx, dir, key, original, crop, spec); err == nil && view != nil {
		return view, nil
	} else if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		removeDerivedCacheFiles(dir, key)
	}
	view, err := DeriveWithSpec(ctx, original, spec)
	if err != nil {
		return nil, err
	}
	if err := saveDerivedCache(ctx, dir, key, original, crop, spec, view); err != nil && ctx.Err() == nil {
		// Cache persistence is an optimization, not a delivery prerequisite.
		removeDerivedCacheFiles(dir, key)
	}
	return view, nil
}

func verifyDeliveryOriginal(original *Image) error {
	if original == nil {
		return fmt.Errorf("image is nil")
	}
	if original.Path == "" {
		return nil
	}
	info, err := os.Lstat(original.Path)
	if err != nil {
		return fmt.Errorf("original image %s is unavailable: %w", original.ID, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("original image %s is not a regular file", original.ID)
	}
	if info.Size() != original.SizeBytes {
		return fmt.Errorf("original image %s size does not match its reference", original.ID)
	}
	return nil
}

func derivedCacheKey(original *Image, crop image.Rectangle, spec DeliverySpec) string {
	canonical := fmt.Sprintf("%d|%s|%d,%d,%d,%d|%d|%d|%d|%d",
		derivedCacheVersion, original.SHA256,
		crop.Min.X, crop.Min.Y, crop.Max.X, crop.Max.Y,
		spec.MaxLongEdge, spec.MaxPixels, spec.MaxBytes, spec.MinLongEdge)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func loadDerivedCache(ctx context.Context, dir, key string, original *Image, crop image.Rectangle, spec DeliverySpec) (*View, error) {
	metaRaw, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if err != nil {
		return nil, err
	}
	var meta derivedCacheMetadata
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return nil, err
	}
	if meta.Version != derivedCacheVersion || meta.OriginalSHA256 != original.SHA256 ||
		meta.Crop != [4]int{crop.Min.X, crop.Min.Y, crop.Max.X, crop.Max.Y} ||
		meta.MaxLongEdge != spec.MaxLongEdge || meta.MaxPixels != spec.MaxPixels ||
		meta.MaxBytes != spec.MaxBytes || meta.MinLongEdge != spec.MinLongEdge ||
		meta.Width <= 0 || meta.Height <= 0 || meta.SizeBytes <= 0 {
		return nil, fmt.Errorf("invalid derived image metadata")
	}
	ext := derivedCacheExtension(meta.MIME)
	if ext == "" {
		return nil, fmt.Errorf("invalid derived image MIME type")
	}
	path := filepath.Join(dir, key+ext)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != meta.SizeBytes {
		return nil, fmt.Errorf("derived image is damaged")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != meta.SHA256 {
		return nil, fmt.Errorf("derived image content does not match its metadata")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold("image/"+format, meta.MIME) ||
		config.Width != meta.Width || config.Height != meta.Height {
		return nil, fmt.Errorf("derived image dimensions do not match its metadata")
	}
	// The content hash was verified above, so the cache hit can construct the
	// reference without decoding every pixel again.
	derived := &Image{
		ID: "image-" + meta.SHA256, MIMEType: meta.MIME,
		Width: meta.Width, Height: meta.Height, SizeBytes: int64(len(raw)),
		SHA256: meta.SHA256, data: bytes.Clone(raw), Source: original.Source,
	}
	return &View{
		Image: derived, X: meta.Crop[0], Y: meta.Crop[1],
		Width: meta.Crop[2] - meta.Crop[0], Height: meta.Crop[3] - meta.Crop[1],
	}, nil
}

func saveDerivedCache(ctx context.Context, dir, key string, original *Image, crop image.Rectangle, spec DeliverySpec, view *View) error {
	if view == nil || view.Image == nil {
		return fmt.Errorf("derived image is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := view.Image.Bytes(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ext := derivedCacheExtension(view.Image.MIMEType)
	if ext == "" {
		return fmt.Errorf("unsupported derived image MIME type")
	}
	meta := derivedCacheMetadata{
		Version: derivedCacheVersion, OriginalSHA256: original.SHA256,
		Crop:        [4]int{crop.Min.X, crop.Min.Y, crop.Max.X, crop.Max.Y},
		MaxLongEdge: spec.MaxLongEdge, MaxPixels: spec.MaxPixels,
		MaxBytes: spec.MaxBytes, MinLongEdge: spec.MinLongEdge,
		MIME: view.Image.MIMEType, SizeBytes: int64(len(raw)),
		SHA256: view.Image.SHA256, Width: view.Image.Width, Height: view.Image.Height,
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if err := writeDerivedFile(dir, key+ext, raw); err != nil {
		return err
	}
	if err := writeDerivedFile(dir, key+".json", metaRaw); err != nil {
		return err
	}
	return nil
}

func writeDerivedFile(dir, name string, raw []byte) error {
	file, err := os.CreateTemp(dir, ".derived-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, filepath.Join(dir, name))
}

func derivedCacheExtension(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	default:
		return ""
	}
}

func removeDerivedCacheFiles(dir, key string) {
	_ = os.Remove(filepath.Join(dir, key+".json"))
	_ = os.Remove(filepath.Join(dir, key+".png"))
	_ = os.Remove(filepath.Join(dir, key+".jpg"))
}
