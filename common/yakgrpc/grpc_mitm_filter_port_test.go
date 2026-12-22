package yakgrpc

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/httptpl"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestMITMFilterPortAndHostnameMatching(t *testing.T) {
	t.Run("bare hostname matches non-default ports", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludeHostnames: []*ypb.FilterDataItem{{
				MatcherType: httptpl.MATCHER_TYPE_GLOB,
				Group:       []string{"example.com"},
			}},
		})
		require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/api", ""))
		require.True(t, filter.IsPassed("GET", "example.com", "https://example.com/", ""))
		require.False(t, filter.IsPassed("GET", "other.com:8080", "http://other.com:8080/api", ""))
	})

	t.Run("explicit host:port pattern is still supported", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludeHostnames: []*ypb.FilterDataItem{{
				MatcherType: httptpl.MATCHER_TYPE_GLOB,
				Group:       []string{"example.com:8080"},
			}},
		})
		require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/api", ""))
		require.False(t, filter.IsPassed("GET", "example.com:9090", "http://example.com:9090/api", ""))
	})

	t.Run("include ports specific list", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludePorts: []string{"80,443"},
		})
		require.True(t, filter.IsPassed("GET", "example.com:80", "http://example.com/", ""))
		require.True(t, filter.IsPassed("GET", "example.com:443", "https://example.com/", ""))
		require.False(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/", ""))
	})

	t.Run("include ports range", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludePorts: []string{"8000-9000"},
		})
		require.True(t, filter.IsPassed("GET", "example.com:8000", "http://example.com:8000/", ""))
		require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/", ""))
		require.True(t, filter.IsPassed("GET", "example.com:9000", "http://example.com:9000/", ""))
		require.False(t, filter.IsPassed("GET", "example.com:7999", "http://example.com:7999/", ""))
		require.False(t, filter.IsPassed("GET", "example.com:9001", "http://example.com:9001/", ""))
	})

	t.Run("empty or wildcard include allows all ports", func(t *testing.T) {
		for _, expressions := range [][]string{nil, {}, {"*"}} {
			filter := NewMITMFilter(&ypb.MITMFilterData{IncludePorts: expressions})
			require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/", ""))
			require.True(t, filter.IsPassed("GET", "example.com:443", "https://example.com/", ""))
		}
	})

	t.Run("exclude ports", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludePorts: []string{"*"},
			ExcludePorts: []string{"8080", "9000-9010"},
		})
		require.False(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/", ""))
		require.False(t, filter.IsPassed("GET", "example.com:9005", "http://example.com:9005/", ""))
		require.True(t, filter.IsPassed("GET", "example.com:80", "http://example.com/", ""))
		require.True(t, filter.IsPassed("GET", "example.com:9011", "http://example.com:9011/", ""))
	})

	t.Run("hostname and port filters combine", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludeHostnames: []*ypb.FilterDataItem{{
				MatcherType: httptpl.MATCHER_TYPE_GLOB,
				Group:       []string{"example.com"},
			}},
			IncludePorts: []string{"80,8000-9000"},
		})
		require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/api", ""))
		require.True(t, filter.IsPassed("GET", "example.com", "http://example.com/", ""))
		require.False(t, filter.IsPassed("GET", "example.com:443", "https://example.com/", ""))
		require.False(t, filter.IsPassed("GET", "other.com:8080", "http://other.com:8080/api", ""))
	})

	t.Run("infer default port from URL scheme", func(t *testing.T) {
		httpOnly := NewMITMFilter(&ypb.MITMFilterData{IncludePorts: []string{"80"}})
		require.True(t, httpOnly.IsPassed("GET", "example.com", "http://example.com/", ""))
		require.False(t, httpOnly.IsPassed("GET", "example.com", "https://example.com/", ""))

		httpsOnly := NewMITMFilter(&ypb.MITMFilterData{IncludePorts: []string{"443"}})
		require.True(t, httpsOnly.IsPassed("GET", "example.com", "https://example.com/", ""))
		require.False(t, httpsOnly.IsPassed("GET", "example.com", "http://example.com/", ""))
	})

	t.Run("explicit port in hostport wins over URL default", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{IncludePorts: []string{"8443"}})
		require.True(t, filter.IsPassed("GET", "example.com:8443", "https://example.com:8443/", ""))
		require.False(t, filter.IsPassed("GET", "example.com", "https://example.com/", ""))
	})

	t.Run("invalid port expressions do not filter everything", func(t *testing.T) {
		require.Nil(t, NewPortMatcher([]string{"not-a-port", "99999", "9000-8000"}))
		filter := NewMITMFilter(&ypb.MITMFilterData{IncludePorts: []string{"invalid"}})
		require.True(t, filter.IsPassed("GET", "example.com:8080", "http://example.com:8080/", ""))
	})

	t.Run("port filter persistence", func(t *testing.T) {
		filter := NewMITMFilter(&ypb.MITMFilterData{
			IncludePorts: []string{"80", "8000-9000"},
			ExcludePorts: []string{"8080"},
		})
		require.False(t, filter.IsEmpty())

		raw, err := marshalMITMFilterData(filter.Data)
		require.NoError(t, err)
		loaded, err := unmarshalMITMFilterData(string(raw))
		require.NoError(t, err)
		require.Equal(t, []string{"80", "8000-9000"}, loaded.GetIncludePorts())
		require.Equal(t, []string{"8080"}, loaded.GetExcludePorts())
	})

	t.Run("IsEmpty recognizes port-only filter", func(t *testing.T) {
		require.False(t, NewMITMFilter(&ypb.MITMFilterData{IncludePorts: []string{"80"}}).IsEmpty())
		require.False(t, NewMITMFilter(&ypb.MITMFilterData{ExcludePorts: []string{"80"}}).IsEmpty())
		require.True(t, NewMITMFilter(&ypb.MITMFilterData{HijackToManual: true}).IsEmpty())
	})
}
