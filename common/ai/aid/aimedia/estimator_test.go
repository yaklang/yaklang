package aimedia

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseTokenEstimatorNormalizesNames(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want TokenEstimator
	}{
		{"conservative", EstimatorConservative},
		{" GRID28\t", EstimatorGrid28},
		{"Grid32\n", EstimatorGrid32},
		{"patch32", EstimatorPatch32},
		{" tile512 ", EstimatorTile512},
	} {
		got, ok := ParseTokenEstimator(tc.raw)
		require.True(t, ok, tc.raw)
		require.Equal(t, tc.want, got)
	}
	for _, raw := range []string{"", " ", "grid64", "unknown"} {
		got, ok := ParseTokenEstimator(raw)
		require.False(t, ok, raw)
		require.Empty(t, got)
	}
}

func TestImageTokenEstimatorsMatchMeasuredSquareImages(t *testing.T) {
	for _, tc := range []struct {
		name      string
		estimator string
		values    map[int]int64
	}{
		{
			name:      "grid28",
			estimator: "grid28",
			values: map[int]int64{
				512:  363,
				768:  786,
				1024: 1371,
				1536: 3027,
			},
		},
		{
			name:      "grid32",
			estimator: "grid32",
			values: map[int]int64{
				512:  258,
				768:  578,
				1024: 1026,
				1536: 2306,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for side, want := range tc.values {
				require.Equal(t, want, EstimateImageTokens(side, side, tc.estimator), "side=%d", side)
			}
		})
	}
}

func TestImageTokenEstimatorsHandleNonSquareImages(t *testing.T) {
	require.Equal(t, int64(1038), EstimateImageTokens(1024, 768, "grid28"))
	require.Equal(t, int64(770), EstimateImageTokens(1024, 768, "grid32"))
	require.Equal(t, int64(277), EstimateImageTokens(700, 300, "grid28"))
	require.Equal(t, int64(222), EstimateImageTokens(700, 300, "grid32"))
	require.Equal(t, int64(534), EstimateImageTokens(513, 769, "grid28"))
	require.Equal(t, int64(534), EstimateImageTokens(769, 513, "grid28"))
}

func TestLegacyImageTokenEstimatorsRemainCompatible(t *testing.T) {
	require.Equal(t, int64(256), EstimateImageTokens(512, 512, "patch32"))
	require.Equal(t, int64(255), EstimateImageTokens(512, 512, "tile512"))
	require.Equal(t, int64(1280), EstimateImageTokens(512, 512, "conservative"))
	// Unknown names and empty configuration keep the safe default.
	require.Equal(t, int64(1280), EstimateImageTokens(512, 512, "unknown"))
	require.Equal(t, int64(1280), EstimateImageTokens(512, 512, ""))
}

func TestImageTokenEstimatorNormalizesCaseAndWhitespace(t *testing.T) {
	require.Equal(t, int64(363), EstimateImageTokens(512, 512, "  GRID28 "))
	require.Equal(t, int64(258), EstimateImageTokens(512, 512, "\tGrid32\n"))
}

func TestImageTokenEstimatorZeroDimensions(t *testing.T) {
	for _, estimator := range []string{"conservative", "grid28", "grid32", "patch32", "tile512"} {
		require.Zero(t, EstimateImageTokens(0, 512, estimator), estimator)
		require.Zero(t, EstimateImageTokens(512, 0, estimator), estimator)
		require.Zero(t, EstimateImageTokens(-1, 512, estimator), estimator)
	}
}
