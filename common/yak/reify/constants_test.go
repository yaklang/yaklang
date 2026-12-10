package reify

import (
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
