package secvectag

import (
	"bytes"
	"net"
	"strings"
)

var (
	httpHeadBodySepCRLF = []byte("\r\n\r\n")
	httpHeadBodySepLF   = []byte("\n\n")
)

// splitHeadBody splits a raw HTTP message into head and body without copying.
func splitHeadBody(raw []byte) (head, body []byte) {
	if idx := bytes.Index(raw, httpHeadBodySepCRLF); idx >= 0 {
		return raw[:idx], raw[idx+len(httpHeadBodySepCRLF):]
	}
	if idx := bytes.Index(raw, httpHeadBodySepLF); idx >= 0 {
		return raw[:idx], raw[idx+len(httpHeadBodySepLF):]
	}
	return raw, nil
}

// firstLine returns the first CRLF (or LF) terminated line of raw.
func firstLine(raw []byte) []byte {
	if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
		line := raw[:idx]
		return bytes.TrimSuffix(line, []byte("\r"))
	}
	return raw
}

// requestTarget returns the request target token of the request line.
func requestTarget(head []byte) []byte {
	line := firstLine(head)
	sp := bytes.IndexByte(line, ' ')
	if sp < 0 {
		return nil
	}
	rest := line[sp+1:]
	if sp2 := bytes.IndexByte(rest, ' '); sp2 >= 0 {
		rest = rest[:sp2]
	}
	return rest
}

// responseStatus parses the status code of an HTTP response head.
func responseStatus(head []byte) int {
	line := firstLine(head)
	if len(line) == 0 {
		return 0
	}
	sp := bytes.IndexByte(line, ' ')
	if sp < 0 || len(line) < sp+4 {
		return 0
	}
	code := 0
	for i := sp + 1; i < len(line) && i < sp+4; i++ {
		ch := line[i]
		if ch < '0' || ch > '9' {
			return 0
		}
		code = code*10 + int(ch-'0')
	}
	return code
}

// headerValue lower-cases and returns the value of the first matching header.
// It scans line by line so no intermediate allocation of the whole head occurs.
func headerValue(head []byte, lowerName string) (string, bool) {
	rest := head
	// Skip the start line.
	if idx := bytes.IndexByte(rest, '\n'); idx >= 0 {
		rest = rest[idx+1:]
	} else {
		return "", false
	}
	for len(rest) > 0 {
		var line []byte
		if idx := bytes.IndexByte(rest, '\n'); idx >= 0 {
			line, rest = rest[:idx], rest[idx+1:]
		} else {
			line, rest = rest, nil
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			continue
		}
		colon := bytes.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		if !strings.EqualFold(string(line[:colon]), lowerName) {
			continue
		}
		return string(bytes.TrimSpace(line[colon+1:])), true
	}
	return "", false
}

// pathOnly strips the query string and fragment from an HTTP request target.
func pathOnly(target []byte) []byte {
	if idx := bytes.IndexAny(target, "?#"); idx >= 0 {
		target = target[:idx]
	}
	// Absolute-form request targets: http://host/path
	if bytes.HasPrefix(target, []byte("http://")) || bytes.HasPrefix(target, []byte("https://")) {
		rest := target
		if idx := bytes.Index(rest, []byte("//")); idx >= 0 {
			rest = rest[idx+2:]
			if slash := bytes.IndexByte(rest, '/'); slash >= 0 {
				return rest[slash:]
			}
			return []byte("/")
		}
	}
	return target
}

// staticAssetExts lists static asset suffixes that are never deep scanned.
var staticAssetExts = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {}, ".svg": {}, ".ico": {},
	".bmp": {}, ".avif": {}, ".woff": {}, ".woff2": {}, ".ttf": {}, ".eot": {}, ".otf": {},
	".css": {}, ".map": {}, ".mp4": {}, ".webm": {}, ".mov": {}, ".mp3": {}, ".wav": {},
	".zip": {}, ".gz": {}, ".br": {}, ".7z": {}, ".rar": {}, ".tar": {}, ".pdf": {},
	".wasm": {}, ".exe": {}, ".dmg": {}, ".apk": {}, ".ipa": {},
}

// isStaticAssetPath reports whether the request path ends with a static asset suffix.
func isStaticAssetPath(target []byte) bool {
	path := pathOnly(target)
	if len(path) == 0 {
		return false
	}
	dot := bytes.LastIndexByte(path, '.')
	if dot < 0 || dot == len(path)-1 {
		return false
	}
	ext := path[dot:]
	if len(ext) > 6 {
		return false
	}
	_, ok := staticAssetExts[strings.ToLower(string(ext))]
	return ok
}

// isMinifiedAssetPath reports whether a JS path is a bundled/minified asset.
func isMinifiedAssetPath(target []byte) bool {
	path := bytes.ToLower(pathOnly(target))
	return bytes.Contains(path, []byte(".min.js")) || bytes.Contains(path, []byte(".bundle.js"))
}

// binaryContentPrefixes are content types whose bodies are never document scanned.
var binaryContentPrefixes = []string{
	"image/", "audio/", "video/", "font/",
	"application/zip", "application/gzip", "application/x-gzip",
	"application/octet-stream", "application/pdf", "application/wasm",
	"application/x-protobuf", "application/protobuf", "application/grpc",
	"application/x-7z-compressed", "application/x-rar-compressed",
	"application/vnd.rar", "application/x-tar", "application/msword",
	"application/vnd.ms-", "application/vnd.openxmlformats-",
}

// isBinaryContentType reports whether a content type should skip document scanning.
func isBinaryContentType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if ct == "" {
		return false
	}
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	for _, prefix := range binaryContentPrefixes {
		if strings.HasPrefix(ct, prefix) {
			return true
		}
	}
	return false
}

// skipDocumentScanContentType reports content types that are structured binary
// or opaque payloads for document scanning purposes.
func skipDocumentScanContentType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if ct == "multipart/form-data" || strings.HasPrefix(ct, "multipart/") {
		return true
	}
	return isBinaryContentType(ct)
}

// truncateForScan bounds a raw HTTP message to max bytes, keeping the head of the
// message so that the request line / headers / body prefix stay parseable.
func truncateForScan(raw []byte, max int) (out []byte, truncated bool) {
	if max <= 0 {
		max = DefaultMaxPayloadBytes
	}
	if len(raw) <= max {
		return raw, false
	}
	return raw[:max], true
}

// shouldScanDocument reports whether a body is worth a localized document scan.
func shouldScanDocument(body []byte) bool {
	return len(body) >= MinLongDocBytes
}

// bodyScanWindow returns the document window of a body: bodies larger than the
// long-doc window are head+tail sampled (fence preserving enough for the
// segmenter) so that tail payloads are not silently dropped.
func bodyScanWindow(body []byte) []byte {
	if len(body) <= MaxLongDocBytes {
		return body
	}
	const headLen = MaxLongDocBytes * 3 / 4
	const tailLen = MaxLongDocBytes - headLen
	buf := make([]byte, 0, MaxLongDocBytes+1)
	buf = append(buf, body[:headLen]...)
	buf = append(buf, '\n')
	buf = append(buf, body[len(body)-tailLen:]...)
	return buf
}

// splitRemoteAddr extracts the bare host part of a "host:port" remote address.
func splitRemoteAddr(remoteAddr string) string {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(remoteAddr, "[]")
}
