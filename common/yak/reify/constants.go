package reify

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// Constant encodings accepted by a string search.
type ConstantEncoding string

const (
	ConstantEncodingUTF8    ConstantEncoding = "utf8"
	ConstantEncodingASCII   ConstantEncoding = "ascii"
	ConstantEncodingUTF16LE ConstantEncoding = "utf16le"
	ConstantEncodingUTF16BE ConstantEncoding = "utf16be"
)

// Stable search error codes. They extend the extract codes with the failures a
// search can report before it reads a value.
const (
	ConstantErrValueRequired    = "E_VALUE_REQUIRED"
	ConstantErrValueInvalid     = "E_VALUE_INVALID"
	ConstantErrSectionNotFound  = "E_SECTION_NOT_FOUND"
	ConstantErrEncodingNotFound = "E_ENCODING_UNKNOWN"
	ConstantErrLimitInvalid     = "E_LIMIT_INVALID"
)

const (
	DefaultConstantLimit    = 200
	DefaultConstantRawBytes = 64
	DefaultConstantPreview  = 80
)

// ConstantSearchRequest describes one exact or substring search. Kind reuses
// ExtractKind, so a caller does not learn a second type vocabulary.
type ConstantSearchRequest struct {
	Kind  ExtractKind
	Value string
	// MinLen and MaxLen bound the reported value size. Zero means no bound.
	MinLen uint64
	MaxLen uint64
	// Sections restricts the scan to named sections. Empty scans every
	// file-backed section.
	Sections []string
	Encoding ConstantEncoding
	// CaseInsensitive folds ascii case for utf8 and ascii strings. The zero
	// value keeps exact case, so a direct caller cannot lowercase by accident.
	CaseInsensitive bool
	// Substring switches from exact value matching to a byte-substring match.
	Substring bool
	// Regex treats Value as a Go regular expression over each section's bytes.
	// It is valid for string_c, string_fixed and bytes; numbers and pointers
	// keep their exact encoding. CaseInsensitive adds (?i).
	Regex bool
	// Limit is the number of matches returned. Zero uses DefaultConstantLimit;
	// a negative value returns every match.
	Limit  int
	Offset int
	// MaxRawBytes bounds raw_hex. Zero uses DefaultConstantRawBytes.
	MaxRawBytes uint64
	// MaxPreview bounds the preview. Zero uses DefaultConstantPreview.
	MaxPreview uint64
	// Endian overrides the target byte order for numeric values.
	Endian core.ByteOrder
}

// ConstantMatch is one address that carries the requested value.
type ConstantMatch struct {
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset"`
	Section    string `json:"section"`
	Kind       string `json:"kind"`
	Size       uint64 `json:"size"`
	// MatchOffset is the substring offset inside the containing C string.
	// Address points at the string start, so xref on it finds the reference.
	MatchOffset uint64 `json:"match_offset,omitempty"`
	Preview     string `json:"preview,omitempty"`
	RawHex      string `json:"raw_hex,omitempty"`
	RawBytes    uint64 `json:"raw_bytes,omitempty"`
	// RawTruncated reports that raw_hex stopped at MaxRawBytes.
	RawTruncated   bool   `json:"raw_truncated,omitempty"`
	SameValueGroup string `json:"same_value_group,omitempty"`
	SameValueCount int    `json:"same_value_count,omitempty"`
}

// ConstantSearchStats records the scan shape.
type ConstantSearchStats struct {
	ScannedSections int    `json:"scanned_sections"`
	ScannedBytes    uint64 `json:"scanned_bytes"`
	ElapsedMS       int64  `json:"elapsed_ms,omitempty"`
}

// ConstantSearchResult is one search. Address failures are reported in Error;
// the Go error is reserved for I/O and loader failures.
type ConstantSearchResult struct {
	Matches     []ConstantMatch     `json:"matches"`
	Total       int                 `json:"total"`
	Kind        string              `json:"kind"`
	Value       string              `json:"value"`
	Encoding    string              `json:"encoding,omitempty"`
	Substring   bool                `json:"substring,omitempty"`
	Group       string              `json:"same_value_group,omitempty"`
	GroupCount  int                 `json:"same_value_count,omitempty"`
	Stats       ConstantSearchStats `json:"stats"`
	Diagnostics []core.Diagnostic   `json:"diagnostics,omitempty"`
	Error       *ExtractError       `json:"error,omitempty"`
}

// SearchConstants opens path and searches for one constant value.
func SearchConstants(ctx context.Context, path string, request ConstantSearchRequest, options ...Option) (*ConstantSearchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	result := SearchConstantsFromArtifactContext(ctx, artifact, request)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// SearchConstantsFromArtifact searches an already loaded image.
func SearchConstantsFromArtifact(artifact *core.Artifact, request ConstantSearchRequest) *ConstantSearchResult {
	return SearchConstantsFromArtifactContext(context.Background(), artifact, request)
}

// SearchConstantsFromArtifactContext is SearchConstantsFromArtifact with a
// cancellation channel. A regex scan over a large image can take long enough
// that the caller must be able to stop it.
func SearchConstantsFromArtifactContext(ctx context.Context, artifact *core.Artifact, request ConstantSearchRequest) *ConstantSearchResult {
	if ctx == nil {
		ctx = context.Background()
	}
	result := &ConstantSearchResult{Kind: request.Kind.String(), Value: request.Value}
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		result.Error = &ExtractError{Code: ExtractErrReadFailed, Message: "artifact has no image or reader"}
		return result
	}
	if !request.Kind.Valid() {
		result.Error = &ExtractError{Code: ExtractErrUnknownKind, Message: fmt.Sprintf("unknown constant kind %d", int(request.Kind))}
		return result
	}
	if request.Value == "" {
		result.Error = &ExtractError{Code: ConstantErrValueRequired, Message: "constant value is required"}
		return result
	}
	if request.Limit == 0 {
		request.Limit = DefaultConstantLimit
	} else if request.Limit < 0 {
		request.Limit = math.MaxInt
	}
	if request.Offset < 0 {
		request.Offset = 0
	}
	encoding, ok := normalizeConstantEncoding(request.Encoding)
	if !ok {
		result.Error = &ExtractError{Code: ConstantErrEncodingNotFound, Message: fmt.Sprintf("unknown encoding %q", request.Encoding)}
		return result
	}
	request.Encoding = encoding
	result.Encoding = string(encoding)
	result.Substring = request.Substring

	sections, err := constantSections(artifact, request.Sections)
	if err != nil {
		result.Error = err
		return result
	}
	if request.Regex {
		return searchConstantsRegex(ctx, artifact, request, sections, result)
	}

	needle, err := encodeConstantValue(artifact, request)
	if err != nil {
		result.Error = err
		return result
	}
	if request.CaseInsensitive && isStringKind(request.Kind) && (encoding == ConstantEncodingUTF8 || encoding == ConstantEncodingASCII) {
		// Fold bytes, not runes: Unicode case folding can change the byte
		// length and would shift every later match offset into the original
		// section bytes.
		needle = asciiFold(needle)
	}

	var groupCounts = map[string]int{}
	started := time.Now()
	for _, section := range sections {
		if section.FileSize == 0 {
			continue
		}
		data, readErr := artifact.Reader.Bytes(section.FileOffset, section.FileSize)
		if readErr != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "constants-read",
				Message: fmt.Sprintf("section %q: %v", section.Name, readErr),
			})
			continue
		}
		result.Stats.ScannedSections++
		result.Stats.ScannedBytes += section.FileSize
		search := data
		if request.CaseInsensitive && isStringKind(request.Kind) && (encoding == ConstantEncodingUTF8 || encoding == ConstantEncodingASCII) {
			search = asciiFold(data)
		}
		index := 0
		for index <= len(search) {
			hit := bytes.Index(search[index:], needle)
			if hit < 0 {
				break
			}
			at := index + hit
			match, ok := constantMatchAt(artifact, section, data, at, needle, request)
			if ok {
				groupCounts[match.SameValueGroup]++
				result.Total++
				if result.Total > request.Offset && len(result.Matches) < request.Limit {
					result.Matches = append(result.Matches, match)
				}
			}
			index = at + 1
			if index > len(search) {
				break
			}
		}
	}
	for index := range result.Matches {
		result.Matches[index].SameValueCount = groupCounts[result.Matches[index].SameValueGroup]
	}
	result.GroupCount = len(groupCounts)
	if len(groupCounts) == 1 {
		for group := range groupCounts {
			result.Group = group
		}
	}
	result.Stats.ElapsedMS = time.Since(started).Milliseconds()
	sort.SliceStable(result.Matches, func(i, j int) bool {
		if result.Matches[i].Address != result.Matches[j].Address {
			return result.Matches[i].Address < result.Matches[j].Address
		}
		return result.Matches[i].Section < result.Matches[j].Section
	})
	return result
}

// searchConstantsRegex scans each file-backed section with a compiled regular
// expression and reports every match as a constant hit. The scan checks ctx so
// a caller or a signal can stop it; completed matches stay in the result.
func searchConstantsRegex(ctx context.Context, artifact *core.Artifact, request ConstantSearchRequest, sections []*core.Section, result *ConstantSearchResult) *ConstantSearchResult {
	if !isByteValueKind(request.Kind) {
		result.Error = &ExtractError{Code: ConstantErrValueInvalid, Message: "regex search supports string_c, string_fixed and bytes"}
		return result
	}
	// A byte scan has no lines of its own, so ^ and $ follow newlines. That is
	// what a caller means by "^Usage:" when searching a string table.
	pattern := "(?m)" + request.Value
	if request.CaseInsensitive {
		pattern = "(?im)" + request.Value
	}
	re, compileErr := regexp.Compile(pattern)
	if compileErr != nil {
		result.Error = &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("invalid regex %q: %v", request.Value, compileErr)}
		return result
	}
	started := time.Now()
	limitPreview := request.MaxPreview
	if limitPreview == 0 {
		limitPreview = DefaultConstantPreview
	}
	rawLimit := request.MaxRawBytes
	if rawLimit == 0 {
		rawLimit = DefaultConstantRawBytes
	}
	for _, section := range sections {
		if err := ctx.Err(); err != nil {
			result.Error = &ExtractError{Code: "E_CANCELED", Message: err.Error()}
			break
		}
		if section.FileSize == 0 {
			continue
		}
		data, readErr := artifact.Reader.Bytes(section.FileOffset, section.FileSize)
		if readErr != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "constants-read",
				Message: fmt.Sprintf("section %q: %v", section.Name, readErr),
			})
			continue
		}
		result.Stats.ScannedSections++
		result.Stats.ScannedBytes += section.FileSize
		// Iterate instead of FindAllIndex: a common pattern on a 100 MiB
		// section must not allocate one index pair per byte, and ctx must be
		// observable between matches. Stop once the page is full.
		searchAt := 0
		for searchAt < len(data) {
			if err := ctx.Err(); err != nil {
				result.Error = &ExtractError{Code: "E_CANCELED", Message: err.Error()}
				break
			}
			location := re.FindIndex(data[searchAt:])
			if location == nil {
				break
			}
			start, end := searchAt+location[0], searchAt+location[1]
			if end <= start {
				searchAt = start + 1
				continue
			}
			searchAt = end
			size := uint64(end - start)
			if request.MinLen > 0 && size < request.MinLen {
				continue
			}
			if request.MaxLen > 0 && size > request.MaxLen {
				continue
			}
			result.Total++
			if result.Total <= request.Offset || len(result.Matches) >= request.Limit {
				if len(result.Matches) >= request.Limit && result.Total > request.Offset+request.Limit {
					break
				}
				continue
			}
			preview := truncateConstantPreview(string(data[start:end]), limitPreview)
			raw, truncated := truncateConstantBytes(data[start:end], rawLimit)
			result.Matches = append(result.Matches, ConstantMatch{
				Address:      section.VirtualAddress + uint64(start),
				FileOffset:   section.FileOffset + uint64(start),
				Section:      section.Name,
				Kind:         request.Kind.String(),
				Size:         size,
				Preview:      preview,
				RawHex:       hex.EncodeToString(raw),
				RawBytes:     uint64(len(raw)),
				RawTruncated: truncated,
			})
			if len(result.Matches) >= request.Limit {
				break
			}
		}
		if result.Error != nil || len(result.Matches) >= request.Limit {
			break
		}
	}
	result.Stats.ElapsedMS = time.Since(started).Milliseconds()
	sort.SliceStable(result.Matches, func(i, j int) bool {
		if result.Matches[i].Address != result.Matches[j].Address {
			return result.Matches[i].Address < result.Matches[j].Address
		}
		return result.Matches[i].Section < result.Matches[j].Section
	})
	return result
}

func constantMatchAt(artifact *core.Artifact, section *core.Section, data []byte, at int, needle []byte, request ConstantSearchRequest) (ConstantMatch, bool) {
	if at < 0 || at+len(needle) > len(data) {
		return ConstantMatch{}, false
	}
	size := uint64(len(needle))
	preview := ""
	rawEnd := at + len(needle)
	start := at
	matchOffset := uint64(0)

	if isStringKind(request.Kind) {
		if request.Kind == ExtractKindStringC {
			end := at
			for end < len(data) && data[end] != 0 {
				end++
			}
			if end == at && len(needle) == 0 {
				return ConstantMatch{}, false
			}
			if !request.Substring {
				// An exact string_c value is a whole C string: it must start
				// after a terminator and end at one. A suffix check alone would
				// match "credential" inside "git-credential".
				if at > 0 && data[at-1] != 0 {
					return ConstantMatch{}, false
				}
				if end != at+len(needle) {
					return ConstantMatch{}, false
				}
			} else {
				// A substring hit may start inside a C string. Report the
				// containing string start so xref finds its users, and keep
				// the offset for callers that need the exact byte.
				for start > 0 && data[start-1] != 0 {
					start--
				}
				matchOffset = uint64(at - start)
			}
			size = uint64(end - start)
			rawEnd = end
			preview = string(data[start:end])
		} else {
			text, ok := decodeConstantString(data[at:rawEnd], request.Encoding)
			if !ok {
				return ConstantMatch{}, false
			}
			preview = text
		}
	}
	if request.MinLen > 0 && size < request.MinLen {
		return ConstantMatch{}, false
	}
	if request.MaxLen > 0 && size > request.MaxLen {
		return ConstantMatch{}, false
	}
	limitPreview := request.MaxPreview
	if limitPreview == 0 {
		limitPreview = DefaultConstantPreview
	}
	if size != uint64(len(needle)) && isStringKind(request.Kind) {
		rawEnd = start + int(size)
	}
	if preview == "" {
		order := request.Endian
		if order == "" || order == core.ByteOrderUnknown {
			order = artifact.Target.ByteOrder
		}
		preview = constantPreview(request.Kind, data[start:rawEnd], order)
	}
	preview = truncateConstantPreview(preview, limitPreview)
	rawLimit := request.MaxRawBytes
	if rawLimit == 0 {
		rawLimit = DefaultConstantRawBytes
	}
	raw, truncated := truncateConstantBytes(data[start:rawEnd], rawLimit)
	return ConstantMatch{
		Address:      section.VirtualAddress + uint64(start),
		FileOffset:   section.FileOffset + uint64(start),
		Section:      section.Name,
		Kind:         request.Kind.String(),
		Size:         size,
		MatchOffset:  matchOffset,
		Preview:      preview,
		RawHex:       hex.EncodeToString(raw),
		RawBytes:     uint64(len(raw)),
		RawTruncated: truncated,
		// Group by the value this address really carries, not by the query.
		// Two strings that share a substring are different values.
		SameValueGroup: constantGroup(request.Kind, data[start:rawEnd]),
	}, true
}

func constantPreview(kind ExtractKind, raw []byte, order core.ByteOrder) string {
	if kind == ExtractKindStringC || kind == ExtractKindStringFixed {
		raw = bytes.TrimRight(raw, "\x00")
		return string(raw)
	}
	if kind == ExtractKindBytes {
		return hex.EncodeToString(raw)
	}
	var binaryOrder binary.ByteOrder = binary.LittleEndian
	if order == core.BigEndian {
		binaryOrder = binary.BigEndian
	}
	switch kind {
	case ExtractKindU8:
		if len(raw) >= 1 {
			return fmt.Sprintf("0x%x", raw[0])
		}
	case ExtractKindU16, ExtractKindI16:
		if len(raw) >= 2 {
			value := binaryOrder.Uint16(raw)
			if kind == ExtractKindI16 {
				return strconv.FormatInt(int64(int16(value)), 10)
			}
			return fmt.Sprintf("0x%x", value)
		}
	case ExtractKindU32, ExtractKindI32, ExtractKindF32:
		if len(raw) >= 4 {
			value := binaryOrder.Uint32(raw)
			if kind == ExtractKindF32 {
				return strconv.FormatFloat(float64(math.Float32frombits(value)), 'g', -1, 32)
			}
			if kind == ExtractKindI32 {
				return strconv.FormatInt(int64(int32(value)), 10)
			}
			return fmt.Sprintf("0x%x", value)
		}
	case ExtractKindU64, ExtractKindI64, ExtractKindF64, ExtractKindPtr:
		if len(raw) >= 8 {
			value := binaryOrder.Uint64(raw)
			if kind == ExtractKindF64 {
				return strconv.FormatFloat(math.Float64frombits(value), 'g', -1, 64)
			}
			if kind == ExtractKindI64 {
				return strconv.FormatInt(int64(value), 10)
			}
			return fmt.Sprintf("0x%x", value)
		}
	}
	return hex.EncodeToString(raw)
}

func truncateConstantPreview(value string, limit uint64) string {
	if limit == 0 || uint64(len(value)) <= limit {
		return value
	}
	return value[:limit] + "..."
}

func truncateConstantBytes(data []byte, limit uint64) ([]byte, bool) {
	if limit == 0 || uint64(len(data)) <= limit {
		return data, false
	}
	return data[:limit], true
}

func isStringKind(kind ExtractKind) bool {
	return kind == ExtractKindStringC || kind == ExtractKindStringFixed
}

// isByteValueKind adds the raw byte kind for the paths that accept a byte
// sequence without decoding it as text.
func isByteValueKind(kind ExtractKind) bool {
	return isStringKind(kind) || kind == ExtractKindBytes
}

// asciiFold lowercases ASCII letters only. The result always has the same
// length as the input, so a match offset stays valid in the unfolded bytes.
func asciiFold(data []byte) []byte {
	folded := make([]byte, len(data))
	for index, value := range data {
		if value >= 'A' && value <= 'Z' {
			value += 'a' - 'A'
		}
		folded[index] = value
	}
	return folded
}

func normalizeConstantEncoding(encoding ConstantEncoding) (ConstantEncoding, bool) {
	switch strings.ToLower(string(encoding)) {
	case "", string(ConstantEncodingUTF8):
		return ConstantEncodingUTF8, true
	case string(ConstantEncodingASCII):
		return ConstantEncodingASCII, true
	case string(ConstantEncodingUTF16LE):
		return ConstantEncodingUTF16LE, true
	case string(ConstantEncodingUTF16BE):
		return ConstantEncodingUTF16BE, true
	default:
		return "", false
	}
}

// encodeConstantValue turns the request value into the byte sequence a match
// must contain. Numeric values use the image byte order unless the request
// overrides it.
func encodeConstantValue(artifact *core.Artifact, request ConstantSearchRequest) ([]byte, *ExtractError) {
	value := strings.TrimSpace(request.Value)
	if isByteValueKind(request.Kind) {
		switch request.Kind {
		case ExtractKindBytes:
			if data, ok := parseConstantHex(value); ok {
				return data, nil
			}
			return []byte(request.Value), nil
		default:
			return encodeConstantString(request.Value, request.Encoding)
		}
	}
	order := request.Endian
	if order == "" || order == core.ByteOrderUnknown {
		order = artifact.Target.ByteOrder
	}
	if order == "" || order == core.ByteOrderUnknown {
		order = core.LittleEndian
	}
	width := request.Kind.FixedSize(pointerWidth(artifact))
	if width == 0 {
		return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("%s has no numeric width", request.Kind)}
	}
	buf := make([]byte, width)
	switch request.Kind {
	case ExtractKindU8, ExtractKindU16, ExtractKindU32, ExtractKindU64, ExtractKindPtr:
		number, err := strconv.ParseUint(value, 0, int(width*8))
		if err != nil {
			return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("value %q is not a %s: %v", value, request.Kind, err)}
		}
		writeConstantUint(buf, number, order)
	case ExtractKindI8, ExtractKindI16, ExtractKindI32, ExtractKindI64:
		number, err := strconv.ParseInt(value, 0, int(width*8))
		if err != nil {
			return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("value %q is not a %s: %v", value, request.Kind, err)}
		}
		writeConstantUint(buf, uint64(number), order)
	case ExtractKindF32:
		number, err := strconv.ParseFloat(value, 32)
		if err != nil {
			return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("value %q is not a float32: %v", value, err)}
		}
		writeConstantUint(buf, uint64(math.Float32bits(float32(number))), order)
	case ExtractKindF64:
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: fmt.Sprintf("value %q is not a float64: %v", value, err)}
		}
		writeConstantUint(buf, math.Float64bits(number), order)
	default:
		return nil, &ExtractError{Code: ExtractErrUnknownKind, Message: fmt.Sprintf("kind %s is not searchable", request.Kind)}
	}
	return buf, nil
}

func writeConstantUint(buf []byte, value uint64, order core.ByteOrder) {
	switch len(buf) {
	case 1:
		buf[0] = byte(value)
	case 2:
		if order == core.BigEndian {
			binary.BigEndian.PutUint16(buf, uint16(value))
		} else {
			binary.LittleEndian.PutUint16(buf, uint16(value))
		}
	case 4:
		if order == core.BigEndian {
			binary.BigEndian.PutUint32(buf, uint32(value))
		} else {
			binary.LittleEndian.PutUint32(buf, uint32(value))
		}
	default:
		if order == core.BigEndian {
			binary.BigEndian.PutUint64(buf, value)
		} else {
			binary.LittleEndian.PutUint64(buf, value)
		}
	}
}

func pointerWidth(artifact *core.Artifact) uint64 {
	if artifact != nil && artifact.Target.Bits > 0 {
		return uint64(artifact.Target.Bits / 8)
	}
	return 8
}

func encodeConstantString(value string, encoding ConstantEncoding) ([]byte, *ExtractError) {
	switch encoding {
	case ConstantEncodingUTF16LE, ConstantEncodingUTF16BE:
		units := utf16.Encode([]rune(value))
		buf := make([]byte, len(units)*2)
		for index, unit := range units {
			if encoding == ConstantEncodingUTF16BE {
				binary.BigEndian.PutUint16(buf[index*2:], unit)
			} else {
				binary.LittleEndian.PutUint16(buf[index*2:], unit)
			}
		}
		return buf, nil
	default:
		if !utf8.ValidString(value) {
			return nil, &ExtractError{Code: ConstantErrValueInvalid, Message: "value is not valid utf-8"}
		}
		return []byte(value), nil
	}
}

func decodeConstantString(data []byte, encoding ConstantEncoding) (string, bool) {
	switch encoding {
	case ConstantEncodingUTF16LE, ConstantEncodingUTF16BE:
		if len(data) < 2 {
			return "", false
		}
		units := make([]uint16, 0, len(data)/2)
		for index := 0; index+1 < len(data); index += 2 {
			if encoding == ConstantEncodingUTF16BE {
				units = append(units, binary.BigEndian.Uint16(data[index:]))
			} else {
				units = append(units, binary.LittleEndian.Uint16(data[index:]))
			}
		}
		runes := utf16.Decode(units)
		if len(runes) > 0 && runes[0] == 0xFFFD {
			return "", false
		}
		return string(runes), true
	default:
		if !utf8.Valid(data) {
			return "", false
		}
		return string(data), true
	}
}

// parseConstantHex accepts the byte forms a CLI user types: 0xdeadbeef,
// "de ad be ef", and de_ad_be_ef. It rejects an odd digit count.
func parseConstantHex(value string) ([]byte, bool) {
	cleaned := strings.TrimSpace(value)
	cleaned = strings.TrimPrefix(cleaned, "0x")
	cleaned = strings.TrimPrefix(cleaned, "0X")
	cleaned = strings.NewReplacer(" ", "", "_", "").Replace(cleaned)
	if cleaned == "" || len(cleaned)%2 != 0 {
		return nil, false
	}
	data, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, false
	}
	return data, true
}

func constantGroup(kind ExtractKind, needle []byte) string {
	digest := sha1.Sum(needle)
	return fmt.Sprintf("%s:%x", kind, digest[:8])
}

func constantSections(artifact *core.Artifact, names []string) ([]*core.Section, *ExtractError) {
	if artifact == nil || artifact.Image == nil {
		return nil, &ExtractError{Code: ExtractErrReadFailed, Message: "artifact has no image"}
	}
	if len(names) == 0 {
		result := make([]*core.Section, 0, len(artifact.Image.Sections))
		for index := range artifact.Image.Sections {
			section := &artifact.Image.Sections[index]
			if section.FileSize > 0 {
				result = append(result, section)
			}
		}
		return result, nil
	}
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" {
			wanted[name] = true
		}
	}
	result := make([]*core.Section, 0, len(wanted))
	for index := range artifact.Image.Sections {
		section := &artifact.Image.Sections[index]
		if wanted[section.Name] && section.FileSize > 0 {
			result = append(result, section)
			delete(wanted, section.Name)
		}
	}
	if len(wanted) > 0 {
		missing := make([]string, 0, len(wanted))
		for name := range wanted {
			missing = append(missing, name)
		}
		sort.Strings(missing)
		return nil, &ExtractError{Code: ConstantErrSectionNotFound, Message: fmt.Sprintf("unknown section(s): %s", strings.Join(missing, ", "))}
	}
	return result, nil
}
