package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLiveResultCacheIsBoundedAndEvictsOldResults(t *testing.T) {
	liveResults.Purge()
	t.Cleanup(liveResults.Purge)
	oldest := createEmptyResult()
	registerLiveResult(oldest)
	var newest *SyntaxFlowResult
	for i := 0; i < liveResultsCapacity; i++ {
		newest = createEmptyResult()
		registerLiveResult(newest)
		require.LessOrEqual(t, liveResults.Count(), liveResultsCapacity)
	}
	require.Nil(t, CreateResultFromUUID(oldest.GetResultUUID()))
	require.Same(t, newest, CreateResultFromUUID(newest.GetResultUUID()))
	registerLiveResult(nil)
	require.Equal(t, liveResultsCapacity, liveResults.Count())
}
