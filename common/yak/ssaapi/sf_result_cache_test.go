package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const cacheTestSourceRule = `desc(mode: "source", language: general)
${*}.pattern_regex(/marker/) as $hit
alert $hit`

func TestSourceQueryResultCachesEvictOldEntries(t *testing.T) {
	target := NewSourceQueryTarget(t.Name(), map[string]string{"sample.txt": "marker"})
	type handle struct {
		uuid string
		id   uint64
	}
	var handles []handle
	for i := 0; i < 66; i++ {
		result, err := target.SyntaxFlowWithError(cacheTestSourceRule, QueryWithMemory())
		require.NoError(t, err)
		require.NotZero(t, result.GetResultID())
		handles = append(handles, handle{result.GetResultUUID(), uint64(result.GetResultID())})
	}

	for i, h := range handles {
		byUUID := CreateResultFromUUID(h.uuid)
		byID := CreateResultFromCache(ssaconfig.SFResultSaveMemory, h.id)
		if i < len(handles)-32 {
			require.Nil(t, byUUID, "old UUID at index %d", i)
			require.Nil(t, byID, "old numeric ID at index %d", i)
			continue
		}
		require.NotNil(t, byUUID, "recent UUID at index %d", i)
		require.Same(t, byUUID, byID)
	}
}

func TestRiskCallbackCanResolveEvictedResult(t *testing.T) {
	target := NewSourceQueryTarget(t.Name(), map[string]string{"sample.txt": "marker"})
	var riskUUID string
	result, err := target.SyntaxFlowWithError(cacheTestSourceRule, QueryWithMemory(),
		QueryWithOnRisk(func(risk *schema.SSARisk, _ ...func(*gorm.DB) error) {
			riskUUID = risk.ResultUUID
			for i := 0; i < 32; i++ {
				registerLiveResult(createEmptyResult())
			}
			_, cached := liveResults.Get(riskUUID)
			require.False(t, cached)
			active := CreateResultFromUUID(riskUUID)
			require.NotNil(t, active)
			value, err := active.GetValue(risk.Variable, int(risk.Index))
			require.NoError(t, err)
			require.Contains(t, value.GetRange().GetText(), "marker")
		}),
	)
	require.NoError(t, err)
	require.NotEmpty(t, riskUUID)
	require.Equal(t, result.GetResultUUID(), riskUUID)
	require.Nil(t, CreateResultFromUUID(riskUUID), "release the result when risk delivery ends")
}

func TestNestedRiskCallbackKeepsOuterResult(t *testing.T) {
	target := NewSourceQueryTarget(t.Name(), map[string]string{"sample.txt": "marker\nmarker"})
	var callbacks int
	result, err := target.SyntaxFlowWithError(cacheTestSourceRule, QueryWithMemory(),
		QueryWithOnRisk(func(risk *schema.SSARisk, _ ...func(*gorm.DB) error) {
			callbacks++
			if callbacks != 1 {
				return
			}
			outer := CreateResultFromUUID(risk.ResultUUID)
			require.NotNil(t, outer)
			other, err := outer.GetValue(risk.Variable, 1)
			require.NoError(t, err)
			require.NotNil(t, other)
			for i := 0; i < resultCacheCapacity; i++ {
				registerLiveResult(createEmptyResult())
			}
			require.NotEmpty(t, outer.BuildRisk(risk.Variable, 1, other))
			require.Equal(t, 2, callbacks)
			require.Same(t, outer, CreateResultFromUUID(risk.ResultUUID))
		}),
	)
	require.NoError(t, err)
	require.Equal(t, 2, callbacks)
	require.Nil(t, CreateResultFromUUID(result.GetResultUUID()))
}
