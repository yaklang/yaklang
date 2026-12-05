package transform

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
	"golang.org/x/text/cases"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/language"
)

// Non-public function, used to parse individual target info types from NTLMType2 messages.
func decodeNTLM2TargetInfo(targetInfoBytes []byte) ([]TargetInfo, bool) {
	/* This helper only supports the standard string-based AV_PAIR types defined for NTLM TargetInfo.
	Known and expected types:
	  Type 0: Terminator subblock (0x0000)
	  Type 1: Server name (UTF-16LE string, e.g., "server")
	  Type 2: Domain name (UTF-16LE string, e.g., "domain.com")
	  Type 3: DNS Server Name subblock (UTF-16LE string, e.g., "server.domain.com")
	  Type 4: DNS Domain Name (UTF-16LE string, e.g., "domain.com")
	All messages processed by this function are expected to end with a type 0 terminator block. Other AV_PAIR
	types (e.g., timestamps, flags) are not handled here and may require different parsing logic. */
	cursor := 0

	retArr := []TargetInfo{}
	totalLen := len(targetInfoBytes)
	if totalLen < 4 {
		output.PrintFrameworkError("Failed to decode target info: TargetInfo bytes buffer is too short")

		return []TargetInfo{}, false
	}

	// Making sure this ends with a terminator block (0x00000000)
	if !bytes.Equal(targetInfoBytes[totalLen-4:], []byte{0x00, 0x00, 0x00, 0x00}) {
		output.PrintFrameworkError("Decoding NTLM Type 2 Target Info failed, invalid targetinfo buffer provided, the provided buffer does not end with a terminator block")

		return []TargetInfo{}, false
	}

	// A terminator-only TargetInfo (4 bytes) is a valid empty AV-pair list in NTLM.
	if totalLen == 4 {
		return retArr, true
	}

	// Actual targetinfo parsing
	for cursor < totalLen-4 {
		if cursor+4 > totalLen-1 {
			output.PrintFrameworkError("Invalid TargetInfo, not enough data in the buffer to parse")

			return retArr, true
		}

		// Grabbing type
		targetInfoType := int(binary.LittleEndian.Uint16(targetInfoBytes[cursor : cursor+2]))
		if targetInfoType == 0 { // Should not really hit/caution
			output.PrintFrameworkWarn("Hit terminator block prematurely during TargetInfo decoding of NTLM Type 2 Message")

			return retArr, true
		}

		// Decoding the value, after length check
		targetInfoLen := binary.LittleEndian.Uint16(targetInfoBytes[cursor+2 : cursor+4])
		if (cursor + 4 + int(targetInfoLen)) > totalLen-1 {
			output.PrintFrameworkError("Decoding NTLM Type 2 Target Info failed, Invalid target info length provided")

			return []TargetInfo{}, false
		}

		value, ok := DecodeUTF16LE(targetInfoBytes[cursor+4 : cursor+4+int(targetInfoLen)])
		if !ok {
			return []TargetInfo{}, false
		}

		retArr = append(retArr, TargetInfo{Type: targetInfoType, Value: value})
		cursor = cursor + 4 + int(targetInfoLen)
	}

	return retArr, true
}

type TargetInfo struct {
	Type  int
	Value string
}

type NTLMType2Message struct {
	TargetName    string
	TargetInfoArr []TargetInfo
	Challenge     []byte
	Flags         uint32
}

// Decodes an NTLM Type 2 message, Spec reference: https://curl.se/rfc/ntlm.html.
// The input value should be a base64 value.
// Returns an NTLMType2Message struct as a value.
func DecodeNTLMType2(stringMessage string) (NTLMType2Message, bool) {
	returnMessage := NTLMType2Message{TargetName: "", TargetInfoArr: nil, Challenge: nil, Flags: 0}
	message := []byte(DecodeBase64(stringMessage))
	if len(message) < 32 {
		output.PrintFrameworkError("NTLMType2Decode Failed: Message too short")

		return NTLMType2Message{}, false
	}

	if !bytes.Equal(message[:8], []byte{0x4e, 0x54, 0x4c, 0x4d, 0x53, 0x53, 0x50, 0x00}) {
		output.PrintFrameworkError("NTLMType2Decode Failed: Invalid NTLMSSP signature")

		return NTLMType2Message{}, false
	}

	if !bytes.Equal(message[8:12], []byte{0x02, 0x00, 0x00, 0x00}) {
		output.PrintFrameworkError("NTLMType2Decode Failed: Message type is not 2")

		return NTLMType2Message{}, false
	}

	// mandatory value parsing
	targetNameLen := uint32(binary.LittleEndian.Uint16(message[12:14]))
	allocatedSize := uint32(binary.LittleEndian.Uint16(message[14:16]))
	targetNameOffset := binary.LittleEndian.Uint32(message[16:20])
	returnMessage.Flags = binary.LittleEndian.Uint32(message[20:24])
	returnMessage.Challenge = message[24:32]

	// optional value parsing
	if (returnMessage.Flags & 0x00800000) != 0 { // Negotiate target info is set
		if int(targetNameOffset+targetNameLen) > len(message)-1 {
			output.PrintFrameworkError("NTLMType2Decode Failed: Message buffer is too short, may be corrupted/truncated")

			return NTLMType2Message{}, false
		}

		targetInfoData := message[targetNameOffset : targetNameOffset+targetNameLen]
		if uint32(len(targetInfoData)) != allocatedSize {
			output.PrintFrameworkError("NTLMType2Decode Failed: targetInfoData does not match reported allocated size")

			return NTLMType2Message{}, false
		}
		targetInfoLen := uint32(binary.LittleEndian.Uint16(message[40:42]))
		targetInfoOffset := binary.LittleEndian.Uint32(message[44:48])

		targetName, ok := DecodeUTF16LE(message[targetNameOffset : targetNameOffset+targetNameLen])
		if !ok {
			return NTLMType2Message{}, false
		}

		targetInfoBuf := message[targetInfoOffset : targetInfoOffset+targetInfoLen]
		targetInfoArr, ok := decodeNTLM2TargetInfo(targetInfoBuf)
		if !ok {
			output.PrintFrameworkError("NTLMType2Decode Failed: could not parse target info")

			return NTLMType2Message{}, false
		}

		returnMessage.TargetName = targetName
		returnMessage.TargetInfoArr = targetInfoArr
		output.PrintfFrameworkDebug("NTLM Type 2: Parsed TargetName: %s", returnMessage.TargetName)
		output.PrintfFrameworkDebug("NTLM Type 2: Parsed TargetInfo Data: %v", returnMessage.TargetInfoArr)
	}

	return returnMessage, true
}

// Converts a provided byte buffer to a UTF-16LE decoded string.
func DecodeUTF16LE(data []byte) (string, bool) {
	decoder := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder()
	utf8bytes, err := decoder.Bytes(data)
	if err != nil {
		output.PrintfFrameworkError("Failed to decode input: %v", err)

		return "", false
	}

	return string(utf8bytes), true
}

func StringToUnicodeByteArray(s string) []byte {
	//nolint:prealloc
	var byteArray []byte
	for _, r := range utf16.Encode([]rune(s)) {
		byteArray = append(byteArray, byte(r&0xFF), byte(r>>8&0xFF))
	}

	return byteArray
}

// Given gzip encoded data, return the decompressed data.
func Inflate(compressed []byte) ([]byte, bool) {
	reader, err := gzip.NewReader(bytes.NewBuffer(compressed))
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return []byte{}, false
	}
	defer reader.Close()

	inflated, err := io.ReadAll(reader)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return []byte{}, false
	}

	return inflated, true
}

// EncodeBase64 uses standard format non-URL safe base64 encoding to encode a string.
func EncodeBase64(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// EncodeBase64URL encodes to URL safe base64 with padding.
func EncodeBase64URL(s string) string {
	return base64.URLEncoding.EncodeToString([]byte(s))
}

// Base64 encodes some input using the format expected by GWT-RPC.
func EncodeBase64GWTRPC(s string) string {
	encodedInput := EncodeBase64(s)
	encodedInput = strings.ReplaceAll(encodedInput, "+", "$")

	return strings.ReplaceAll(encodedInput, "/", "_")
}

// EncodeBase64Chunks creates a slice of maxiumum size base64 strings, where the maxChunkSize is
// the calculated base64 chunk size and not of the original data. This is useful when you know you
// need to send some data in a chunked manner and the target contains a data size restriction, but
// you do not want to guess at the size of encoded data.
//
// If a chunk size maximum is requested that is larger than the encoded string will be the only
// chunk.
func EncodeBase64Chunks(s string, maxChunkSize uint) []string {
	// An example helps demonstrate why this is useful. Take the following string:
	//
	// 1234567890123456789012345678901234567890
	//
	// If you need to send this data to a target and the target limits you to 10 bytes of
	// base64 data, you cannot just split the string of base64 if the parser is strict, and you
	// also can't just split the raw data before encoding in a predictable manner due to
	// padding. For example:
	//
	// $ printf '1234567890' | base64 -w0 | wc -c
	// 16
	//
	// 1/3 is often stated, but misses padding, as you can see in the 10-10/3 example:
	//
	// $ printf '1234567' | base64 -w0 | wc -c
	// 12
	//
	// The optimal size is actually to ensure the block smaller fits, which 1234, 12345, and
	// 123456 all fit into. This means the optimal fit for the first block to use the most
	// space possible is 123456:
	//
	// $ printf '123456' | base64 -w0 | wc -c
	// 8
	//
	// While the n/3-1 rule works for most cases of pre-base64 encoded data, there is the need
	// to ensure you minimize requests by figuring out what the best block size is. That's what
	// all *this* (hand waving) does.

	// corner case, fail exit early
	if len(s) == 0 {
		return []string{}
	}
	// calculate the maximum base64 size with padding
	maxSize := func(n int) int {
		return (((4 * n / 3) + 3) & ^3)
	}
	// start with a chunk size that is 2/3 the size and subtract one, this normally gives the
	// closest fit, but because of "computer numbers" rounding can be iffy so this ensures that
	// the chunk size calculation iterates to the best block size.
	chunkSize := (len(s) / int(maxChunkSize)) - (len(s) / int(maxChunkSize) / 3) - 1
	for {
		if maxSize(chunkSize) > int(maxChunkSize) {
			chunkSize--

			break
		}
		chunkSize++
	}
	chunks := []string{}
	for i := 0; i < len(s); i += chunkSize {
		end := i + chunkSize
		if end > len(s) {
			end = len(s)
		}
		chunks = append(chunks, base64.StdEncoding.EncodeToString([]byte(s[i:end])))
	}

	return chunks
}

// DecodeBase64 decodes base64 with standard encoding.
func DecodeBase64(s string) string {
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return ""
	}

	return string(decoded)
}

// DecodeBase64URL decodes URL safe base64 variant.
func DecodeBase64URL(s string) string {
	// Internally uses the non-padded version for decoding so this will allow forcing padded
	// data to be non-padded and support both transparently.
	s = strings.ReplaceAll(s, `=`, ``)
	decoded, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return ""
	}

	return string(decoded)
}

// Reimplement the strings.Title functionality.
func Title(s string) string {
	return cases.Title(language.Und, cases.NoLower).String(s)
}

// URL encode every character in the provided string.
func URLEncodeString(inputString string) string {
	encodedChars := ""
	var encodedCharsSb315 strings.Builder
	for _, char := range inputString {
		encodedCharsSb315.WriteString("%" + strconv.FormatInt(int64(char), 16))
	}
	encodedChars += encodedCharsSb315.String()

	return encodedChars
}

// PackLittleInt16 packs a little-endian 16-bit integer as a string.
func PackLittleInt16(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.LittleEndian, int16(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackLittleInt32 packs a little-endian 32-bit integer as a string.
func PackLittleInt32(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.LittleEndian, int32(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackLittleInt64 packs a little-endian 64-bit integer as a string.
func PackLittleInt64(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.LittleEndian, int64(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackBigInt16 packs a big-endian 16-bit integer as a string.
func PackBigInt16(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.BigEndian, int16(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackBigInt32 packs a big-endian 32-bit integer as a string.
func PackBigInt32(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.BigEndian, int32(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackBigInt64 packs a big-endian 64-bit integer as a string.
func PackBigInt64(n int) string {
	var packed strings.Builder

	err := binary.Write(&packed, binary.BigEndian, int64(n))
	if err != nil {
		output.PrintFrameworkError(err.Error())
	}

	return packed.String()
}

// PackBigFloat32 packs a 32 bit float as a string.
func PackBigFloat32(f float32) string {
	var packed bytes.Buffer

	_ = binary.Write(&packed, binary.BigEndian, f)

	return packed.String()
}

// UnpackBigInt16 reads a big-endian unsigned 16-bit integer from the first two
// bytes of b, the inverse of PackBigInt16. It returns false if b is too short.
func UnpackBigInt16(b []byte) (int, bool) {
	if len(b) < 2 {
		output.PrintFrameworkError("UnpackBigInt16: need at least 2 bytes")

		return 0, false
	}

	return int(binary.BigEndian.Uint16(b)), true
}

// UnpackBigInt32 reads a big-endian unsigned 32-bit integer from the first four
// bytes of b, the inverse of PackBigInt32. It returns false if b is too short.
func UnpackBigInt32(b []byte) (int, bool) {
	if len(b) < 4 {
		output.PrintFrameworkError("UnpackBigInt32: need at least 4 bytes")

		return 0, false
	}

	return int(binary.BigEndian.Uint32(b)), true
}

// UnpackBigInt64 reads a big-endian 64-bit integer from the first eight bytes of
// b, the inverse of PackBigInt64. It returns false if b is too short.
func UnpackBigInt64(b []byte) (int, bool) {
	if len(b) < 8 {
		output.PrintFrameworkError("UnpackBigInt64: need at least 8 bytes")

		return 0, false
	}

	return int(binary.BigEndian.Uint64(b)), true
}

// UnpackLittleInt16 reads a little-endian unsigned 16-bit integer from the first
// two bytes of b, the inverse of PackLittleInt16. It returns false if b is too short.
func UnpackLittleInt16(b []byte) (int, bool) {
	if len(b) < 2 {
		output.PrintFrameworkError("UnpackLittleInt16: need at least 2 bytes")

		return 0, false
	}

	return int(binary.LittleEndian.Uint16(b)), true
}

// UnpackLittleInt32 reads a little-endian unsigned 32-bit integer from the first
// four bytes of b, the inverse of PackLittleInt32. It returns false if b is too short.
func UnpackLittleInt32(b []byte) (int, bool) {
	if len(b) < 4 {
		output.PrintFrameworkError("UnpackLittleInt32: need at least 4 bytes")

		return 0, false
	}

	return int(binary.LittleEndian.Uint32(b)), true
}

// UnpackLittleInt64 reads a little-endian 64-bit integer from the first eight
// bytes of b, the inverse of PackLittleInt64. It returns false if b is too short.
func UnpackLittleInt64(b []byte) (int, bool) {
	if len(b) < 8 {
		output.PrintFrameworkError("UnpackLittleInt64: need at least 8 bytes")

		return 0, false
	}

	return int(binary.LittleEndian.Uint64(b)), true
}

// UnpackBigFloat32 reads a big-endian 32-bit float from the first four bytes of
// b, the inverse of PackBigFloat32. It returns false if b is too short.
func UnpackBigFloat32(b []byte) (float32, bool) {
	if len(b) < 4 {
		output.PrintFrameworkError("UnpackBigFloat32: need at least 4 bytes")

		return 0, false
	}

	return math.Float32frombits(binary.BigEndian.Uint32(b)), true
}
