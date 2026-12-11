package reify

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestSearchConstantsStringC(t *testing.T) {
	artifact := extractFixture(t)
	result := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindStringC,
		Value: "hello extract",
	})
	require.Nil(t, result.Error)
	require.Equal(t, 1, result.Total)
	require.Equal(t, uint64(0x1000), result.Matches[0].Address)
	require.Equal(t, uint64(0x1000), result.Matches[0].FileOffset)
	require.Equal(t, ".data", result.Matches[0].Section)
	require.Equal(t, uint64(13), result.Matches[0].Size)
	require.Equal(t, "hello extract", result.Matches[0].Preview)
	require.NotEmpty(t, result.Matches[0].SameValueGroup)
	require.Equal(t, 1, result.Matches[0].SameValueCount)
}

func TestSearchConstantsSubstringCaseAndSections(t *testing.T) {
	artifact := extractFixture(t)
	result := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:            ExtractKindStringC,
		Value:           "EXTRACT",
		Substring:       true,
		CaseInsensitive: true,
		Sections:        []string{".data"},
		Encoding:        ConstantEncodingUTF8,
		MaxPreview:      8,
	})
	require.Nil(t, result.Error)
	require.Equal(t, 1, result.Total)
	// The hit is inside "hello extract"; report the containing string start
	// so xref on the address finds the users, plus the exact match offset.
	require.Equal(t, uint64(0x1000), result.Matches[0].Address)
	require.Equal(t, uint64(6), result.Matches[0].MatchOffset)
	require.Equal(t, "hello ex...", result.Matches[0].Preview)
	require.Equal(t, uint64(13), result.Matches[0].Size)

	missing := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:     ExtractKindStringC,
		Value:    "hello",
		Sections: []string{".missing"},
	})
	require.NotNil(t, missing.Error)
	require.Equal(t, ConstantErrSectionNotFound, missing.Error.Code)
}

func TestSearchConstantsNumericAndEncoding(t *testing.T) {
	artifact := extractFixture(t)
	u32 := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindU32,
		Value: "0x12345678",
	})
	require.Nil(t, u32.Error)
	require.Equal(t, 1, u32.Total)
	require.Equal(t, uint64(0x1020), u32.Matches[0].Address)
	require.Equal(t, "0x12345678", u32.Matches[0].Preview)

	utf16 := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:     ExtractKindStringFixed,
		Value:    "hi",
		Encoding: ConstantEncodingUTF16LE,
	})
	require.Nil(t, utf16.Error)
	require.Equal(t, 0, utf16.Total)
}

func TestSearchConstantsErrorsAndLimits(t *testing.T) {
	artifact := extractFixture(t)
	unknown := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKind(99),
		Value: "x",
	})
	require.NotNil(t, unknown.Error)
	require.Equal(t, ExtractErrUnknownKind, unknown.Error.Code)

	invalid := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindU32,
		Value: "not-a-number",
	})
	require.NotNil(t, invalid.Error)
	require.Equal(t, ConstantErrValueInvalid, invalid.Error.Code)

	empty := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{Kind: ExtractKindStringC})
	require.NotNil(t, empty.Error)
	require.Equal(t, ConstantErrValueRequired, empty.Error.Code)

	page := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:   ExtractKindStringFixed,
		Value:  "A",
		Offset: 1,
		Limit:  2,
	})
	require.Nil(t, page.Error)
	require.Equal(t, 16, page.Total)
	require.Len(t, page.Matches, 2)
	require.Equal(t, uint64(0x20f1), page.Matches[0].Address)
}

func TestSearchConstantsBytesHex(t *testing.T) {
	artifact := extractFixture(t)
	result := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindBytes,
		Value: "78 56 34 12",
	})
	require.Nil(t, result.Error)
	require.Equal(t, 1, result.Total)
	require.Equal(t, uint64(0x1020), result.Matches[0].Address)
	require.Equal(t, "78563412", result.Matches[0].RawHex)
	require.Equal(t, "bytes", result.Kind)
	require.Equal(t, core.LittleEndian, artifact.Target.ByteOrder)
}

// TestSearchConstantsRegex covers the by-value search mode that replaces the
// strings --match family. The scan must stop at the requested limit and keep
// the same address/preview contract as an exact match.
func TestSearchConstantsRegex(t *testing.T) {
	artifact := extractFixture(t)
	result := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:     ExtractKindStringC,
		Value:    "hel+o.*extract",
		Regex:    true,
		Sections: []string{".data"},
		Limit:    1,
	})
	require.Nil(t, result.Error)
	require.Equal(t, 1, result.Total)
	require.Len(t, result.Matches, 1)
	require.Equal(t, uint64(0x1000), result.Matches[0].Address)
	require.Equal(t, "hello extract", result.Matches[0].Preview)

	numeric := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindU32,
		Value: "0x.*",
		Regex: true,
	})
	require.NotNil(t, numeric.Error)
	require.Equal(t, ConstantErrValueInvalid, numeric.Error.Code)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	stopped := SearchConstantsFromArtifactContext(canceled, artifact, ConstantSearchRequest{
		Kind:  ExtractKindStringC,
		Value: "hello",
		Regex: true,
	})
	require.NotNil(t, stopped.Error)
	require.Equal(t, "E_CANCELED", stopped.Error.Code)
}

// searchFixture builds a one-section image so a test can place exact bytes.
func searchFixture(t *testing.T, payload []byte) *core.Artifact {
	t.Helper()
	image := make([]byte, 0x1000+len(payload))
	copy(image[0x1000:], payload)
	reader, err := core.NewByteReader("fixture", bytes.NewReader(image), int64(len(image)))
	require.NoError(t, err)
	reader, err = reader.WithOrder(core.LittleEndian)
	require.NoError(t, err)
	return &core.Artifact{
		Origin: core.Origin{Name: "fixture"},
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{Sections: []core.Section{
			{Name: ".data", VirtualAddress: 0x1000, FileOffset: 0x1000, FileSize: uint64(len(payload)), MemorySize: uint64(len(payload)), Writable: true},
		}},
		Reader: reader,
		Hints:  &core.BoundaryHints{},
	}
}

// TestSearchConstantsASCIIFoldKeepsOffsets pins the fold to one byte per byte.
// bytes.ToLower turned U+0130 into three bytes and shifted every later offset.
func TestSearchConstantsASCIIFoldKeepsOffsets(t *testing.T) {
	artifact := searchFixture(t, []byte("\xc4\xb0CREDENTIAL\x00"))
	result := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:            ExtractKindStringC,
		Value:           "credential",
		Substring:       true,
		CaseInsensitive: true,
	})
	require.Nil(t, result.Error)
	require.Equal(t, 1, result.Total)
	require.Equal(t, uint64(0x1000), result.Matches[0].Address)
	require.Equal(t, uint64(2), result.Matches[0].MatchOffset)
	require.Equal(t, uint64(12), result.Matches[0].Size)
	require.Equal(t, "\xc4\xb0CREDENTIAL", result.Matches[0].Preview)
}

// TestSearchConstantsExactStringCNeedsLeadingBoundary requires a whole C
// string for an exact match: a suffix of "git-credential" is not a match.
func TestSearchConstantsExactStringCNeedsLeadingBoundary(t *testing.T) {
	artifact := searchFixture(t, []byte("git-credential\x00credential\x00"))
	exact := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindStringC,
		Value: "credential",
	})
	require.Nil(t, exact.Error)
	require.Equal(t, 1, exact.Total)
	require.Equal(t, uint64(0x100f), exact.Matches[0].Address)
	require.Equal(t, "credential", exact.Matches[0].Preview)

	substring := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:      ExtractKindStringC,
		Value:     "credential",
		Substring: true,
	})
	require.Nil(t, substring.Error)
	require.Equal(t, 2, substring.Total)
	require.Equal(t, uint64(0x1000), substring.Matches[0].Address)
	require.Equal(t, uint64(4), substring.Matches[0].MatchOffset)
	require.Equal(t, "git-credential", substring.Matches[0].Preview)
}

// TestSearchConstantsGroupsExactMatchedValue groups by the string a hit really
// carries. Two strings that share a substring are not the same value.
func TestSearchConstantsGroupsExactMatchedValue(t *testing.T) {
	artifact := searchFixture(t, []byte("alpha\x00alphabet\x00alpha\x00"))
	substring := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:      ExtractKindStringC,
		Value:     "alpha",
		Substring: true,
	})
	require.Nil(t, substring.Error)
	require.Equal(t, 3, substring.Total)
	groups := map[string]ConstantMatch{}
	for _, match := range substring.Matches {
		groups[match.Preview] = match
	}
	require.Len(t, groups, 2)
	require.Equal(t, 2, groups["alpha"].SameValueCount)
	require.Equal(t, 1, groups["alphabet"].SameValueCount)
	require.NotEqual(t, groups["alpha"].SameValueGroup, groups["alphabet"].SameValueGroup)
	require.Equal(t, 2, substring.GroupCount)
	require.Empty(t, substring.Group)

	exact := SearchConstantsFromArtifact(artifact, ConstantSearchRequest{
		Kind:  ExtractKindStringC,
		Value: "alpha",
	})
	require.Nil(t, exact.Error)
	require.Equal(t, 2, exact.Total)
	require.Equal(t, 1, exact.GroupCount)
	require.NotEmpty(t, exact.Group)
	require.Equal(t, 2, exact.Matches[0].SameValueCount)
	require.Equal(t, exact.Group, exact.Matches[0].SameValueGroup)
}

// TestSearchConstantsBytesAreRawValues keeps --kind bytes out of the text
// paths: no case folding and no UTF-8 requirement.
func TestSearchConstantsBytesAreRawValues(t *testing.T) {
	text := searchFixture(t, []byte("abcd\x00"))
	folded := SearchConstantsFromArtifact(text, ConstantSearchRequest{
		Kind:            ExtractKindBytes,
		Value:           "41424344",
		CaseInsensitive: true,
	})
	require.Nil(t, folded.Error)
	require.Equal(t, 0, folded.Total)

	exact := SearchConstantsFromArtifact(text, ConstantSearchRequest{
		Kind:  ExtractKindBytes,
		Value: "61626364",
	})
	require.Nil(t, exact.Error)
	require.Equal(t, 1, exact.Total)
	require.Equal(t, "61626364", exact.Matches[0].RawHex)

	binary := searchFixture(t, []byte{0x48, 0x89, 0x5c, 0x24, 0x08})
	hit := SearchConstantsFromArtifact(binary, ConstantSearchRequest{
		Kind:  ExtractKindBytes,
		Value: "48895c2408",
	})
	require.Nil(t, hit.Error)
	require.Equal(t, 1, hit.Total)
	require.Equal(t, "48895c2408", hit.Matches[0].RawHex)
}
