package reify

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ExtractKind is the stable enumeration of data decoders. The numeric values
// are part of the public contract: the CLI, the MCP schema and the yaklib
// constants all use them, so a caller never passes a free-form string.
type ExtractKind int

const (
	ExtractKindStringC     ExtractKind = 1
	ExtractKindStringFixed ExtractKind = 2
	ExtractKindBytes       ExtractKind = 3
	ExtractKindU8          ExtractKind = 4
	ExtractKindU16         ExtractKind = 5
	ExtractKindU32         ExtractKind = 6
	ExtractKindU64         ExtractKind = 7
	ExtractKindI8          ExtractKind = 8
	ExtractKindI16         ExtractKind = 9
	ExtractKindI32         ExtractKind = 10
	ExtractKindI64         ExtractKind = 11
	ExtractKindF32         ExtractKind = 12
	ExtractKindF64         ExtractKind = 13
	ExtractKindPtr         ExtractKind = 14
	ExtractKindCStrPtr     ExtractKind = 15
)

// Stable names. A caller may use either the constant or the name.
const (
	ExtractKindStringCName     = "string_c"
	ExtractKindStringFixedName = "string_fixed"
	ExtractKindBytesName       = "bytes"
	ExtractKindU8Name          = "u8"
	ExtractKindU16Name         = "u16"
	ExtractKindU32Name         = "u32"
	ExtractKindU64Name         = "u64"
	ExtractKindI8Name          = "i8"
	ExtractKindI16Name         = "i16"
	ExtractKindI32Name         = "i32"
	ExtractKindI64Name         = "i64"
	ExtractKindF32Name         = "f32"
	ExtractKindF64Name         = "f64"
	ExtractKindPtrName         = "ptr"
	ExtractKindCStrPtrName     = "cstr_ptr"
)

// ExtractKindNames maps every kind to its wire name.
var ExtractKindNames = map[ExtractKind]string{
	ExtractKindStringC:     ExtractKindStringCName,
	ExtractKindStringFixed: ExtractKindStringFixedName,
	ExtractKindBytes:       ExtractKindBytesName,
	ExtractKindU8:          ExtractKindU8Name,
	ExtractKindU16:         ExtractKindU16Name,
	ExtractKindU32:         ExtractKindU32Name,
	ExtractKindU64:         ExtractKindU64Name,
	ExtractKindI8:          ExtractKindI8Name,
	ExtractKindI16:         ExtractKindI16Name,
	ExtractKindI32:         ExtractKindI32Name,
	ExtractKindI64:         ExtractKindI64Name,
	ExtractKindF32:         ExtractKindF32Name,
	ExtractKindF64:         ExtractKindF64Name,
	ExtractKindPtr:         ExtractKindPtrName,
	ExtractKindCStrPtr:     ExtractKindCStrPtrName,
}

// ExtractKindByName maps a wire name to its constant.
var ExtractKindByName = func() map[string]ExtractKind {
	result := make(map[string]ExtractKind, len(ExtractKindNames))
	for kind, name := range ExtractKindNames {
		result[name] = kind
	}
	return result
}()

// String returns the stable wire name.
func (k ExtractKind) String() string {
	if name, ok := ExtractKindNames[k]; ok {
		return name
	}
	return fmt.Sprintf("unknown(%d)", int(k))
}

// Valid reports whether k is a known kind.
func (k ExtractKind) Valid() bool {
	_, ok := ExtractKindNames[k]
	return ok
}

// RequiresSize reports whether the kind needs an explicit byte count.
func (k ExtractKind) RequiresSize() bool {
	return k == ExtractKindStringFixed || k == ExtractKindBytes
}

// FixedSize returns the byte width of a numeric or pointer kind. Zero means the
// kind has no fixed width.
func (k ExtractKind) FixedSize(pointerBytes uint64) uint64 {
	switch k {
	case ExtractKindU8, ExtractKindI8:
		return 1
	case ExtractKindU16, ExtractKindI16:
		return 2
	case ExtractKindU32, ExtractKindI32, ExtractKindF32:
		return 4
	case ExtractKindU64, ExtractKindI64, ExtractKindF64:
		return 8
	case ExtractKindPtr, ExtractKindCStrPtr:
		if pointerBytes == 0 {
			return 8
		}
		return pointerBytes
	default:
		return 0
	}
}

// ParseExtractKind accepts a wire name. It is the only string-to-kind entry
// point; no caller should compare raw strings itself.
func ParseExtractKind(name string) (ExtractKind, error) {
	kind, ok := ExtractKindByName[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return 0, fmt.Errorf("unknown extract kind %q", name)
	}
	return kind, nil
}

// Extract error codes. They are stable strings a caller may switch on.
const (
	ExtractErrAddrUnmapped   = "E_ADDR_UNMAPPED"
	ExtractErrAddrOutOfRange = "E_ADDR_OUT_OF_RANGE"
	ExtractErrTruncated      = "E_TRUNCATED"
	ExtractErrSizeRequired   = "E_SIZE_REQUIRED"
	ExtractErrUnknownKind    = "E_UNKNOWN_KIND"
	ExtractErrReadFailed     = "E_READ_FAILED"
)

// ExtractError is one decoding failure that still leaves a result value.
type ExtractError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ExtractRequest selects one address and one decoder.
type ExtractRequest struct {
	// Address is a virtual address, or a file offset when FileOffset is true.
	Address uint64
	// FileOffset reads Address as a file offset instead of a virtual address.
	FileOffset bool
	Kind       ExtractKind
	// Size is required by string_fixed and bytes.
	Size uint64
	// MaxBytes bounds a string read. Zero uses 256.
	MaxBytes uint64
	// Endian overrides the target byte order for numeric reads.
	Endian core.ByteOrder
}

// ExtractedData is one decoded value plus its provenance.
type ExtractedData struct {
	Address         uint64        `json:"address"`
	FileOffset      uint64        `json:"file_offset"`
	Kind            string        `json:"kind"`
	Size            uint64        `json:"size"`
	Truncated       bool          `json:"truncated"`
	Section         string        `json:"section,omitempty"`
	Source          string        `json:"source,omitempty"`
	Encoding        string        `json:"encoding,omitempty"`
	RawBytes        []byte        `json:"raw_bytes,omitempty"`
	StringValue     string        `json:"string_value,omitempty"`
	UintValue       *uint64       `json:"uint_value,omitempty"`
	IntValue        *int64        `json:"int_value,omitempty"`
	FloatValue      *float64      `json:"float_value,omitempty"`
	PointerValue    *uint64       `json:"pointer_value,omitempty"`
	ResolvedAddress uint64        `json:"resolved_address,omitempty"`
	Error           *ExtractError `json:"error,omitempty"`
}

// Extract opens path and decodes one value. Address failures are reported in
// the returned data's Error field; the Go error is reserved for I/O and loader
// failures.
func Extract(ctx context.Context, path string, request ExtractRequest, options ...Option) (*ExtractedData, error) {
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return ExtractFromArtifact(artifact, request), nil
}

// ExtractFromArtifact decodes one value from an already loaded artifact.
func ExtractFromArtifact(artifact *core.Artifact, request ExtractRequest) *ExtractedData {
	result := &ExtractedData{Kind: request.Kind.String()}
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		result.Error = &ExtractError{Code: ExtractErrReadFailed, Message: "artifact has no image or reader"}
		return result
	}
	if !request.Kind.Valid() {
		result.Error = &ExtractError{Code: ExtractErrUnknownKind, Message: fmt.Sprintf("unknown extract kind %d", int(request.Kind))}
		return result
	}
	if request.Kind.RequiresSize() && request.Size == 0 {
		result.Error = &ExtractError{Code: ExtractErrSizeRequired, Message: fmt.Sprintf("%s requires --size", request.Kind)}
		return result
	}
	order := request.Endian
	if order == "" || order == core.ByteOrderUnknown {
		order = artifact.Target.ByteOrder
	}

	section, address, delta, available, err := locateExtract(artifact, request)
	if err != nil {
		*result = *err
		return result
	}
	result.Address = address
	result.FileOffset = section.FileOffset + delta
	result.Section = section.Name
	result.Source = extractSource(section.Name, sectionExecutable(artifact, section))

	pointerBytes := uint64(artifact.Target.Bits / 8)
	if pointerBytes == 0 {
		pointerBytes = 8
	}
	switch request.Kind {
	case ExtractKindStringC:
		maxBytes := request.MaxBytes
		if maxBytes == 0 {
			maxBytes = 256
		}
		data, _, readErr := readExtractBytes(artifact, section, delta, available, maxBytes, maxBytes)
		end := len(data)
		nul := -1
		for index, value := range data {
			if value == 0 {
				nul = index
				end = index
				break
			}
		}
		result.Size = uint64(end)
		result.RawBytes = bytes.Clone(data[:end])
		result.StringValue = string(result.RawBytes)
		result.Encoding = encodingOf(result.RawBytes)
		if nul >= 0 {
			// A terminator inside the available bytes completes the string even
			// when the section ended before the max-byte cap.
			result.Truncated = false
			if readErr != nil && readErr.Code != ExtractErrTruncated {
				result.Error = readErr
			}
			return result
		}
		// The read hit the max-byte cap or the end of the file-backed section
		// before a terminator.
		result.Truncated = true
		if readErr != nil && readErr.Code != ExtractErrTruncated {
			result.Error = readErr
			return result
		}
		result.Error = &ExtractError{Code: ExtractErrTruncated, Message: fmt.Sprintf("no NUL terminator in %d bytes at 0x%x", len(data), address)}
		return result
	case ExtractKindStringFixed:
		data, truncated, readErr := readExtractBytes(artifact, section, delta, available, request.Size, request.Size)
		result.Size = uint64(len(data))
		result.RawBytes = data
		result.Truncated = truncated
		result.StringValue = string(trimNul(data))
		result.Encoding = encodingOf(trimNul(data))
		if readErr != nil {
			result.Error = readErr
			return result
		}
		return result
	case ExtractKindBytes:
		data, truncated, readErr := readExtractBytes(artifact, section, delta, available, request.Size, request.Size)
		result.Size = uint64(len(data))
		result.RawBytes = data
		result.Truncated = truncated
		result.Encoding = "raw"
		if readErr != nil {
			result.Error = readErr
			return result
		}
		return result
	case ExtractKindCStrPtr:
		data, truncated, readErr := readExtractBytes(artifact, section, delta, available, pointerBytes, pointerBytes)
		result.Size = uint64(len(data))
		result.RawBytes = data
		result.Truncated = truncated
		if readErr != nil {
			result.Error = readErr
			return result
		}
		pointer, decodeErr := decodeUint(data, order)
		if decodeErr != nil {
			result.Error = &ExtractError{Code: ExtractErrReadFailed, Message: decodeErr.Error()}
			return result
		}
		result.PointerValue = &pointer
		result.Encoding = string(order)
		if pointer == 0 {
			return result
		}
		targetSection, targetAddress, targetDelta, targetAvailable, locateErr := locateVirtual(artifact, pointer)
		if locateErr != nil {
			locateErr.Address = address
			locateErr.RawBytes = data
			result.Error = &ExtractError{Code: locateErr.Error.Code, Message: fmt.Sprintf("pointer 0x%x: %s", pointer, locateErr.Error.Message)}
			return result
		}
		result.ResolvedAddress = targetAddress
		maxBytes := request.MaxBytes
		if maxBytes == 0 {
			maxBytes = 256
		}
		textBytes, _, textErr := readExtractBytes(artifact, targetSection, targetDelta, targetAvailable, maxBytes, maxBytes)
		end := len(textBytes)
		found := false
		for index, value := range textBytes {
			if value == 0 {
				end = index
				found = true
				break
			}
		}
		result.StringValue = string(textBytes[:end])
		result.Encoding = encodingOf(textBytes[:end])
		if found {
			result.Truncated = false
		} else {
			result.Truncated = true
		}
		if textErr != nil && textErr.Code != ExtractErrTruncated {
			result.Error = textErr
		}
		return result
	default:
		width := request.Kind.FixedSize(pointerBytes)
		data, truncated, readErr := readExtractBytes(artifact, section, delta, available, width, width)
		result.Size = uint64(len(data))
		result.RawBytes = data
		result.Truncated = truncated
		result.Encoding = string(order)
		if readErr != nil {
			result.Error = readErr
			return result
		}
		value, decodeErr := decodeUint(data, order)
		if decodeErr != nil {
			result.Error = &ExtractError{Code: ExtractErrReadFailed, Message: decodeErr.Error()}
			return result
		}
		fillNumeric(result, request.Kind, value)
		return result
	}
}

func locateExtract(artifact *core.Artifact, request ExtractRequest) (*core.Section, uint64, uint64, uint64, *ExtractedData) {
	if request.FileOffset {
		for index := range artifact.Image.Sections {
			section := &artifact.Image.Sections[index]
			if request.Address < section.FileOffset || request.Address-section.FileOffset >= section.FileSize {
				continue
			}
			delta := request.Address - section.FileOffset
			return section, section.VirtualAddress + delta, delta, section.FileSize - delta, nil
		}
		// The ELF/PE/Mach-O header is not a section. A file-offset read of
		// the header (e.g. e_entry at 0x18) must still work, so fall back to
		// the raw file as a synthetic section when the offset is in range.
		if artifact.Origin.Size > 0 && request.Address < uint64(artifact.Origin.Size) {
			fileSize := uint64(artifact.Origin.Size)
			section := &core.Section{Name: "<file>", FileOffset: 0, FileSize: fileSize, VirtualAddress: 0}
			return section, request.Address, request.Address, fileSize - request.Address, nil
		}
		return nil, 0, 0, 0, &ExtractedData{
			Address: request.Address, FileOffset: request.Address, Kind: request.Kind.String(),
			Error: &ExtractError{Code: ExtractErrAddrOutOfRange, Message: fmt.Sprintf("file offset 0x%x is not in a file-backed section", request.Address)},
		}
	}
	section, address, delta, available, err := locateVirtual(artifact, request.Address)
	if err != nil {
		err.Kind = request.Kind.String()
		return nil, 0, 0, 0, err
	}
	return section, address, delta, available, nil
}

func locateVirtual(artifact *core.Artifact, address uint64) (*core.Section, uint64, uint64, uint64, *ExtractedData) {
	section, ok := artifact.Image.SectionAt(address)
	if !ok {
		return nil, 0, 0, 0, &ExtractedData{
			Address: address,
			Error:   &ExtractError{Code: ExtractErrAddrUnmapped, Message: fmt.Sprintf("address 0x%x is not in any section", address)},
		}
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return nil, 0, 0, 0, &ExtractedData{
			Address: address, Section: section.Name,
			Error: &ExtractError{Code: ExtractErrAddrOutOfRange, Message: fmt.Sprintf("address 0x%x is past the file-backed bytes of section %q", address, section.Name)},
		}
	}
	return section, address, delta, section.FileSize - delta, nil
}

func readExtractBytes(artifact *core.Artifact, section *core.Section, delta, available, wanted, maxBytes uint64) ([]byte, bool, *ExtractError) {
	if wanted == 0 {
		wanted = 1
	}
	requested := wanted
	truncated := false
	if wanted > available {
		wanted = available
		truncated = true
	}
	if maxBytes > 0 && wanted > maxBytes {
		wanted = maxBytes
		truncated = true
	}
	if wanted == 0 {
		return nil, true, &ExtractError{Code: ExtractErrAddrOutOfRange, Message: fmt.Sprintf("no file-backed bytes at 0x%x in section %q", section.VirtualAddress+delta, section.Name)}
	}
	data, err := artifact.Reader.Bytes(section.FileOffset+delta, wanted)
	if err != nil {
		return nil, truncated, &ExtractError{Code: ExtractErrReadFailed, Message: err.Error()}
	}
	if truncated {
		return data, true, &ExtractError{Code: ExtractErrTruncated, Message: fmt.Sprintf("read %d of %d bytes at 0x%x in section %q", len(data), requested, section.VirtualAddress+delta, section.Name)}
	}
	return data, false, nil
}

func decodeUint(data []byte, order core.ByteOrder) (uint64, error) {
	if len(data) > 8 {
		return 0, fmt.Errorf("numeric read is %d bytes, want at most 8", len(data))
	}
	if len(data) == 0 {
		return 0, fmt.Errorf("numeric read has no bytes")
	}
	var value uint64
	if order == core.BigEndian {
		for _, item := range data {
			value = value<<8 | uint64(item)
		}
		return value, nil
	}
	for index := len(data) - 1; index >= 0; index-- {
		value = value<<8 | uint64(data[index])
	}
	return value, nil
}

func fillNumeric(result *ExtractedData, kind ExtractKind, value uint64) {
	switch kind {
	case ExtractKindU8, ExtractKindU16, ExtractKindU32, ExtractKindU64:
		result.UintValue = &value
	case ExtractKindI8, ExtractKindI16, ExtractKindI32, ExtractKindI64:
		width := kind.FixedSize(8) * 8
		var signed int64
		if width >= 64 {
			signed = int64(value)
		} else {
			shift := 64 - width
			signed = int64(value<<shift) >> shift
		}
		result.IntValue = &signed
	case ExtractKindF32:
		float := float64(math.Float32frombits(uint32(value)))
		result.FloatValue = &float
	case ExtractKindF64:
		float := math.Float64frombits(value)
		result.FloatValue = &float
	case ExtractKindPtr:
		result.PointerValue = &value
	}
}

func encodingOf(data []byte) string {
	if utf8.Valid(data) {
		return "utf-8"
	}
	return "binary"
}

func trimNul(data []byte) []byte {
	for len(data) > 0 && data[len(data)-1] == 0 {
		data = data[:len(data)-1]
	}
	return data
}

func sectionExecutable(artifact *core.Artifact, section *core.Section) bool {
	if artifact == nil || artifact.Hints == nil {
		return false
	}
	for _, region := range artifact.Hints.ExecSections {
		if section.VirtualAddress >= region.Address && section.VirtualAddress-region.Address < region.Size {
			return true
		}
	}
	return false
}

func extractSource(name string, executable bool) string {
	if executable {
		return "text"
	}
	lower := strings.ToLower(name)
	switch {
	case lower == "<file>":
		return "file_header"
	case strings.Contains(lower, "rodata"), strings.Contains(lower, "rdata"):
		return "rodata"
	case strings.Contains(lower, "data"), strings.Contains(lower, "bss"), strings.Contains(lower, "got"):
		return "data"
	default:
		return "section"
	}
}

// ExtractKindCatalog returns every kind in numeric order. It is the single
// table the CLI and MCP schema read.
func ExtractKindCatalog() []ExtractKind {
	kinds := make([]ExtractKind, 0, len(ExtractKindNames))
	for kind := ExtractKind(1); kind <= ExtractKindCStrPtr; kind++ {
		if kind.Valid() {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// ParseExtractEndian parses an explicit endian override.
func ParseExtractEndian(raw string) (core.ByteOrder, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", "target":
		return "", nil
	case "little", "le":
		return core.LittleEndian, nil
	case "big", "be":
		return core.BigEndian, nil
	default:
		return "", fmt.Errorf("unknown endian %q (want little, big or auto)", raw)
	}
}
