package yaklib

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func TestMarshalYakitRiskKeepsWireFormatAndInputTimestamps(t *testing.T) {
	record := &schema.Risk{
		Hash:          "fixture-risk",
		Title:         "Audit fixture",
		Details:       strconv.Quote(`{"finding":"synthetic"}`),
		QuotedRequest: strconv.Quote(string([]byte{0, 65, 255})),
	}
	created, updated := time.Unix(123, 0), time.Unix(456, 0)
	record.CreatedAt, record.UpdatedAt = created, updated
	lower := time.Now().Unix()

	level, payload := MarshalYakitOutput(record)
	require.Equal(t, "json-risk", level)
	var decoded struct {
		CreatedAt int64
		UpdatedAt int64
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &decoded))
	require.GreaterOrEqual(t, decoded.CreatedAt, lower)
	require.LessOrEqual(t, decoded.CreatedAt, time.Now().Unix())
	require.Equal(t, decoded.CreatedAt, decoded.UpdatedAt)

	expected := record.ToGRPCModel()
	expected.CreatedAt, expected.UpdatedAt = decoded.CreatedAt, decoded.UpdatedAt
	legacy, err := utils.ToMapParams(expected)
	require.NoError(t, err)
	legacy["Request"] = []uint{0, 65, 255}
	legacy["Response"] = []uint{}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), payload)
	require.Equal(t, created, record.CreatedAt)
	require.Equal(t, updated, record.UpdatedAt)
}

func TestMarshalYakitRiskSupportsConcurrentReadOnlyReplay(t *testing.T) {
	record := &schema.Risk{Hash: "concurrent-fixture"}
	var workers sync.WaitGroup
	for range 16 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 32 {
				level, payload := MarshalYakitOutput(record)
				if level != "json-risk" || payload == "" {
					t.Errorf("marshal risk event: level=%q", level)
					return
				}
			}
		}()
	}
	workers.Wait()
	require.True(t, record.CreatedAt.IsZero())
	require.True(t, record.UpdatedAt.IsZero())
}

func TestMarshalYakitRiskNil(t *testing.T) {
	level, payload := MarshalYakitOutput((*schema.Risk)(nil))
	require.Empty(t, level)
	require.Empty(t, payload)
}
