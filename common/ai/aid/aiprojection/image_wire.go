package aiprojection

import (
	"encoding/base64"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aispec"
)

// Image markers are prompt-only placeholders emitted by timeline rendering.
// They preserve an image's timeline position without putting binary data into
// the prompt text. The projection layer replaces a marker with an image_url
// content part, so the provider sees text/image interleaving in order.
//
// The marker carries the process nonce to keep user-supplied text from
// authorizing an image attachment. Markers are always removed before sending.
const imageMarkerPrefix = "@@YAK_IMAGE_PART_"

// WireImage is the request-local transport form of one image. DataURI is
// prepared once by the image ingress path; projection never re-encodes bytes.
type WireImage struct {
	MIME    string
	DataURI string
	SHA256  string
	Bytes   int64
	Tokens  int64
}

type wireImageEntry struct {
	image    WireImage
	lastUsed time.Time
	size     int64
}

const (
	maxWireImages = 512
	maxWireBytes  = int64(256 << 20)
)

var gWireImages = struct {
	sync.Mutex
	m     map[string]*wireImageEntry
	total int64
}{m: make(map[string]*wireImageEntry)}

// ImageMarker returns the stable, nonce-guarded marker for an image ID.
func ImageMarker(imageID string) string {
	return imageMarkerPrefix + projectionNonce + ":" + imageID + "@@"
}

// ImageDataURI builds the OpenAI-compatible data URI for an image.
func ImageDataURI(mimeType string, raw []byte) string {
	if mimeType == "" {
		mimeType = "image/png"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

// RegisterWireImages publishes the images selected for the next projection.
// Keys are image IDs embedded in markers. The registry is content-addressed:
// registering the same ID twice is harmless. Callers must prune markers for
// unselected images before sending.
func RegisterWireImages(images map[string]WireImage) {
	if len(images) == 0 {
		return
	}
	gWireImages.Lock()
	defer gWireImages.Unlock()
	now := time.Now()
	for id, img := range images {
		if id == "" || img.DataURI == "" {
			continue
		}
		size := int64(len(img.DataURI))
		if entry, ok := gWireImages.m[id]; ok {
			gWireImages.total += size - entry.size
			entry.image = img
			entry.lastUsed = now
			entry.size = size
			continue
		}
		gWireImages.m[id] = &wireImageEntry{image: img, lastUsed: now, size: size}
		gWireImages.total += size
	}
	for len(gWireImages.m) > maxWireImages || gWireImages.total > maxWireBytes {
		var oldestID string
		var oldest time.Time
		for id, entry := range gWireImages.m {
			if oldestID == "" || entry.lastUsed.Before(oldest) {
				oldestID, oldest = id, entry.lastUsed
			}
		}
		if oldestID == "" {
			break
		}
		gWireImages.total -= gWireImages.m[oldestID].size
		delete(gWireImages.m, oldestID)
	}
}

// LookupWireImage returns a registered image for marker expansion.
func LookupWireImage(id string) (WireImage, bool) {
	gWireImages.Lock()
	defer gWireImages.Unlock()
	entry, ok := gWireImages.m[id]
	if !ok {
		return WireImage{}, false
	}
	entry.lastUsed = time.Now()
	return entry.image, true
}

// ResetWireImagesForTest clears the process-local image wire registry.
func ResetWireImagesForTest() {
	gWireImages.Lock()
	defer gWireImages.Unlock()
	gWireImages.m = make(map[string]*wireImageEntry)
	gWireImages.total = 0
}

// HasImageMarkers reports whether text contains at least one image marker.
func HasImageMarkers(text string) bool {
	return strings.Contains(text, imageMarkerPrefix)
}

// ImageMarkerIDs returns the image IDs referenced by markers in text.
func ImageMarkerIDs(text string) map[string]bool {
	out := make(map[string]bool)
	for {
		start := strings.Index(text, imageMarkerPrefix)
		if start < 0 {
			return out
		}
		id, end, ok := parseImageMarkerAt(text, start)
		if !ok {
			return out
		}
		out[id] = true
		text = text[end:]
	}
}

// AllImageMarkersPresent reports whether every requested image has a marker.
// Callers use it to fall back to the legacy tail-merge path when a prompt view
// (for example a lightweight recent window) contains image references without
// position markers. Sending an image at the end is preferable to dropping it.
func AllImageMarkersPresent(text string, imageIDs []string) bool {
	if len(imageIDs) == 0 {
		return true
	}
	have := ImageMarkerIDs(text)
	for _, id := range imageIDs {
		if id != "" && !have[id] {
			return false
		}
	}
	return true
}

// PruneImageMarkers keeps markers for selected images and replaces the rest
// with a stable textual omission notice. The marker itself never reaches the
// model.
func PruneImageMarkers(text string, keep map[string]bool) string {
	if !HasImageMarkers(text) {
		return text
	}
	var buf strings.Builder
	for {
		start := strings.Index(text, imageMarkerPrefix)
		if start < 0 {
			buf.WriteString(text)
			break
		}
		buf.WriteString(text[:start])
		id, end, ok := parseImageMarkerAt(text, start)
		if !ok {
			buf.WriteString(text[start:])
			break
		}
		if keep[id] {
			buf.WriteString(text[start:end])
		} else {
			buf.WriteString("[image not attached: " + id + "]")
		}
		text = text[end:]
	}
	return buf.String()
}

// DedupeImageMarkers keeps the first marker for each image ID and replaces
// later markers with a stable textual note. This makes the number of image
// parts sent by projection equal to the number of unique images charged by
// prepareImages, even when several Timeline items reference the same image.
// The first occurrence is kept so an append-only Timeline keeps the image in
// the earliest cache-stable prefix. Markers are never leaked to the model.
func DedupeImageMarkers(text string) string {
	if !HasImageMarkers(text) {
		return text
	}
	var buf strings.Builder
	seen := make(map[string]bool)
	for {
		start := strings.Index(text, imageMarkerPrefix)
		if start < 0 {
			buf.WriteString(text)
			break
		}
		buf.WriteString(text[:start])
		id, end, ok := parseImageMarkerAt(text, start)
		if !ok {
			buf.WriteString(text[start:])
			break
		}
		if seen[id] {
			buf.WriteString("[image already attached earlier: " + id + "]")
		} else {
			seen[id] = true
			buf.WriteString(text[start:end])
		}
		text = text[end:]
	}
	return buf.String()
}

// StripImageMarkers removes every image marker without adding an omission
// notice. Used for non-native routes where pixels are not attached at all.
func StripImageMarkers(text string) string {
	if !HasImageMarkers(text) {
		return text
	}
	var buf strings.Builder
	for {
		start := strings.Index(text, imageMarkerPrefix)
		if start < 0 {
			buf.WriteString(text)
			break
		}
		buf.WriteString(text[:start])
		_, end, ok := parseImageMarkerAt(text, start)
		if !ok {
			buf.WriteString(text[start:])
			break
		}
		text = text[end:]
	}
	return buf.String()
}

// ExpandImageMarkers converts a section's text into provider content parts.
// It returns the original string when the section contains no marker, keeping
// the no-image path byte-for-byte compatible. Unresolved markers become text
// notes rather than leaking control markers to the model.
func ExpandImageMarkers(text string, resolve func(string) (WireImage, bool)) any {
	if !HasImageMarkers(text) {
		return text
	}
	var parts []*aispec.ChatContent
	var textBuf strings.Builder
	flush := func() {
		if textBuf.Len() == 0 {
			return
		}
		parts = append(parts, aispec.NewUserChatContentText(textBuf.String()))
		textBuf.Reset()
	}
	rest := text
	for {
		start := strings.Index(rest, imageMarkerPrefix)
		if start < 0 {
			textBuf.WriteString(rest)
			break
		}
		textBuf.WriteString(rest[:start])
		id, end, ok := parseImageMarkerAt(rest, start)
		if !ok {
			textBuf.WriteString(rest[start:])
			break
		}
		flush()
		if img, found := resolve(id); found && img.DataURI != "" {
			parts = append(parts, aispec.NewUserChatContentImageUrl(img.DataURI))
		} else {
			parts = append(parts, aispec.NewUserChatContentText("[image not attached: "+id+"]"))
		}
		rest = rest[end:]
	}
	flush()
	if len(parts) == 0 {
		return text
	}
	return parts
}

func parseImageMarkerAt(text string, start int) (id string, end int, ok bool) {
	prefixEnd := start + len(imageMarkerPrefix)
	if prefixEnd >= len(text) {
		return "", 0, false
	}
	colon := strings.IndexByte(text[prefixEnd:], ':')
	if colon < 0 {
		return "", 0, false
	}
	// The marker prefix is followed by the process nonce and then ':'. Match the
	// exact nonce so literal user text cannot smuggle a marker.
	if text[prefixEnd:prefixEnd+colon] != projectionNonce {
		return "", 0, false
	}
	idStart := prefixEnd + colon + 1
	tail := text[idStart:]
	closeAt := strings.Index(tail, "@@")
	if closeAt < 0 {
		return "", 0, false
	}
	id = tail[:closeAt]
	if id == "" {
		return "", 0, false
	}
	return id, idStart + closeAt + 2, true
}
