package aimedia

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/draw"
)

const (
	// DefaultDeliveryMaxBytes is the per-image transport target. It is
	// deliberately independent from a request-level byte budget.
	DefaultDeliveryMaxBytes    = int64(2 * 1024 * 1024)
	DefaultDeliveryMinLongEdge = 512
)

// View records the mapping from model image pixels to original image pixels.
// Browser CSS/device coordinates require the caller's additional device scale.
type View struct {
	Image  *Image `json:"image"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (v View) OriginalPoint(x, y float64) (float64, float64, error) {
	if v.Image == nil || x < 0 || y < 0 || x > float64(v.Image.Width) || y > float64(v.Image.Height) {
		return 0, 0, fmt.Errorf("point is outside the model image")
	}
	return float64(v.X) + x*float64(v.Width)/float64(v.Image.Width), float64(v.Y) + y*float64(v.Height)/float64(v.Image.Height), nil
}

// DeliverySpec is the deterministic image delivery contract. It constrains
// geometry first and only then spends CPU on byte-oriented re-encoding.
type DeliverySpec struct {
	Crop        image.Rectangle // Empty selects the full image.
	MaxLongEdge int             // Required; maximum model-visible long edge.
	MaxPixels   int64           // Optional total-pixel limit; <=0 means no extra limit.
	MaxBytes    int64           // Optional per-image byte target; <=0 keeps PNG-only compatibility.
	MinLongEdge int             // Byte-driven downscale floor; <=0 uses DefaultDeliveryMinLongEdge.
}

// Derive preserves the original. Empty crop selects the full image; bounds are
// strict, and a tiny crop cannot silently turn into a completely different view.
func Derive(ctx context.Context, original *Image, crop image.Rectangle, maxEdge int) (*View, error) {
	return DeriveWithSpec(ctx, original, DeliverySpec{Crop: crop, MaxLongEdge: maxEdge})
}

// DeriveWithSpec keeps the original immutable and produces a deterministic
// delivery view. It prefers a zero-reencode fast path, then geometric scaling,
// then adaptive PNG/JPEG byte convergence.
func DeriveWithSpec(ctx context.Context, original *Image, spec DeliverySpec) (*View, error) {
	if ctx == nil {
		return nil, fmt.Errorf("image input context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	crop, bounds, targetWidth, targetHeight, err := deliveryGeometry(original, spec)
	if err != nil {
		return nil, err
	}
	width, height := crop.Dx(), crop.Dy()
	if deliveryFastPath(original, crop, bounds, targetWidth, targetHeight, spec) {
		return &View{Image: original, Width: width, Height: height}, nil
	}
	raw, err := original.Bytes(ctx)
	if err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	scaled := scaleDeliveryImage(decoded, crop, targetWidth, targetHeight)
	encoded, mimeType, err := encodeDeliveryImage(ctx, scaled, spec.MaxBytes)
	if err != nil {
		return nil, err
	}
	if spec.MaxBytes > 0 && int64(len(encoded)) > spec.MaxBytes {
		encoded, mimeType, err = shrinkDeliveryImage(ctx, decoded, crop, targetWidth, targetHeight, spec, encoded, mimeType)
		if err != nil {
			return nil, err
		}
	}
	derived, err := FromBytes(ctx, encoded, mimeType)
	if err != nil {
		return nil, err
	}
	derived.Source = original.Source
	return &View{Image: derived, X: crop.Min.X, Y: crop.Min.Y, Width: width, Height: height}, nil
}

func deliveryGeometry(original *Image, spec DeliverySpec) (image.Rectangle, image.Rectangle, int, int, error) {
	if original == nil {
		return image.Rectangle{}, image.Rectangle{}, 0, 0, fmt.Errorf("image is nil")
	}
	if spec.MaxLongEdge <= 0 {
		return image.Rectangle{}, image.Rectangle{}, 0, 0, fmt.Errorf("maximum image edge must be positive")
	}
	bounds := image.Rect(0, 0, original.Width, original.Height)
	crop := spec.Crop
	if crop == (image.Rectangle{}) {
		crop = bounds
	}
	if crop.Empty() || !crop.In(bounds) {
		return image.Rectangle{}, image.Rectangle{}, 0, 0, fmt.Errorf("crop must be inside the original image")
	}
	width, height, err := deliveryTargetSize(crop.Dx(), crop.Dy(), spec.MaxLongEdge, spec.MaxPixels)
	if err != nil {
		return image.Rectangle{}, image.Rectangle{}, 0, 0, err
	}
	return crop, bounds, width, height, nil
}

func deliveryFastPath(original *Image, crop, bounds image.Rectangle, width, height int, spec DeliverySpec) bool {
	if original == nil || crop != bounds || width != crop.Dx() || height != crop.Dy() {
		return false
	}
	switch original.MIMEType {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return false
	}
	return spec.MaxBytes <= 0 || original.SizeBytes <= spec.MaxBytes
}

func deliveryTargetSize(width, height, maxLongEdge int, maxPixels int64) (int, int, error) {
	if width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("crop must have positive dimensions")
	}
	if maxLongEdge <= 0 {
		return 0, 0, fmt.Errorf("maximum image edge must be positive")
	}
	scale := 1.0
	if width > maxLongEdge || height > maxLongEdge {
		scale = float64(maxLongEdge) / float64(max(width, height))
	}
	if maxPixels > 0 {
		pixels := int64(width) * int64(height)
		if pixels > maxPixels {
			pixelScale := math.Sqrt(float64(maxPixels) / float64(pixels))
			if pixelScale < scale {
				scale = pixelScale
			}
		}
	}
	targetWidth := max(1, int(math.Round(float64(width)*scale)))
	targetHeight := max(1, int(math.Round(float64(height)*scale)))
	// Rounding must never exceed the geometric contract.
	targetWidth = min(targetWidth, maxLongEdge)
	targetHeight = min(targetHeight, maxLongEdge)
	for maxPixels > 0 && int64(targetWidth)*int64(targetHeight) > maxPixels {
		if targetWidth >= targetHeight && targetWidth > 1 {
			targetWidth--
		} else if targetHeight > 1 {
			targetHeight--
		} else {
			break
		}
	}
	return targetWidth, targetHeight, nil
}

func scaleDeliveryImage(decoded image.Image, crop image.Rectangle, width, height int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), decoded, crop, draw.Src, nil)
	return dst
}

func encodeDeliveryImage(ctx context.Context, img image.Image, maxBytes int64) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	pngRaw, err := encodeDeliveryPNG(img)
	if err != nil {
		return nil, "", err
	}
	if maxBytes <= 0 || int64(len(pngRaw)) <= maxBytes {
		return pngRaw, "image/png", nil
	}
	opaque := img
	if imageHasAlpha(img) {
		opaque = compositeOnWhite(img)
	}
	bestRaw, bestMIME := pngRaw, "image/png"
	for _, quality := range []int{85, 75, 65} {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		raw, err := encodeDeliveryJPEG(opaque, quality)
		if err != nil {
			return nil, "", err
		}
		if int64(len(raw)) <= maxBytes {
			return raw, "image/jpeg", nil
		}
		if len(raw) < len(bestRaw) {
			bestRaw, bestMIME = raw, "image/jpeg"
		}
	}
	return bestRaw, bestMIME, nil
}

func encodeDeliveryPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeDeliveryJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func imageHasAlpha(img image.Image) bool {
	type opaqueImage interface {
		Opaque() bool
	}
	if opaque, ok := img.(opaqueImage); ok {
		return !opaque.Opaque()
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, alpha := img.At(x, y).RGBA(); alpha != 0xffff {
				return true
			}
		}
	}
	return false
}

func compositeOnWhite(img image.Image) *image.RGBA {
	dst := image.NewRGBA(img.Bounds())
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Over)
	return dst
}

func shrinkDeliveryImage(ctx context.Context, decoded image.Image, crop image.Rectangle, width, height int, spec DeliverySpec, bestRaw []byte, bestMIME string) ([]byte, string, error) {
	minEdge := effectiveMinLongEdge(spec.MaxLongEdge, spec.MinLongEdge, max(width, height))
	currentLongEdge := max(width, height)
	for currentLongEdge > minEdge {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		nextLongEdge := int(math.Floor(float64(currentLongEdge) * 0.85))
		if nextLongEdge >= currentLongEdge {
			nextLongEdge = currentLongEdge - 1
		}
		if nextLongEdge < minEdge {
			nextLongEdge = minEdge
		}
		nextWidth, nextHeight, err := deliveryTargetSize(crop.Dx(), crop.Dy(), nextLongEdge, spec.MaxPixels)
		if err != nil {
			return nil, "", err
		}
		if nextWidth >= width && nextHeight >= height {
			break
		}
		width, height = nextWidth, nextHeight
		currentLongEdge = max(width, height)
		candidate := scaleDeliveryImage(decoded, crop, width, height)
		raw, mimeType, err := encodeDeliveryImage(ctx, candidate, spec.MaxBytes)
		if err != nil {
			return nil, "", err
		}
		bestRaw, bestMIME = raw, mimeType
		if int64(len(raw)) <= spec.MaxBytes {
			break
		}
	}
	return bestRaw, bestMIME, nil
}

func effectiveMinLongEdge(maxLongEdge, configured, currentLongEdge int) int {
	if configured <= 0 {
		configured = DefaultDeliveryMinLongEdge
	}
	if configured > maxLongEdge {
		configured = maxLongEdge
	}
	if configured > currentLongEdge {
		configured = currentLongEdge
	}
	return max(1, configured)
}

// TokenEstimator names a deterministic, provider-independent image token
// heuristic. It is not a billing claim.
type TokenEstimator string

const (
	EstimatorConservative TokenEstimator = "conservative"
	EstimatorGrid28       TokenEstimator = "grid28"
	EstimatorGrid32       TokenEstimator = "grid32"
	EstimatorPatch32      TokenEstimator = "patch32"
	EstimatorTile512      TokenEstimator = "tile512"
)

// ParseTokenEstimator normalizes a configured estimator name. An empty or
// unknown name is invalid so callers can fall back to a model profile.
func ParseTokenEstimator(raw string) (TokenEstimator, bool) {
	estimator := TokenEstimator(strings.ToLower(strings.TrimSpace(raw)))
	switch estimator {
	case EstimatorConservative, EstimatorGrid28, EstimatorGrid32, EstimatorPatch32, EstimatorTile512:
		return estimator, true
	default:
		return "", false
	}
}

// EstimateImageTokens estimates model-visible cost, never PNG/base64 bytes.
// Conservative is deliberately an upper local heuristic, not a billing claim.
// Actual provider input usage is observed separately; its difference from a
// local text estimate is not a measurement of visual tokens.
func EstimateImageTokens(width, height int, estimator string) int64 {
	if width <= 0 || height <= 0 {
		return 0
	}
	parsed, ok := ParseTokenEstimator(estimator)
	if !ok {
		parsed = EstimatorConservative
	}
	patches := ((int64(width) + 31) / 32) * ((int64(height) + 31) / 32)
	tiles := ((int64(width) + 511) / 512) * ((int64(height) + 511) / 512)
	switch parsed {
	case EstimatorGrid28:
		return ((int64(width)+27)/28)*((int64(height)+27)/28) + 2
	case EstimatorGrid32:
		return ((int64(width)+31)/32)*((int64(height)+31)/32) + 2
	case EstimatorPatch32:
		return patches
	case EstimatorTile512:
		return 85 + 170*tiles
	default:
		return max(256+4*patches, 85+170*tiles)
	}
}
