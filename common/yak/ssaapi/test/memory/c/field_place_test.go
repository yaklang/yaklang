package c

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestCFieldPlaceResolution checks that nested struct fields keep their names
// and their byte ranges in the resolved place, not just in the FieldAddr key.
func TestCFieldPlaceResolution(t *testing.T) {
	p, err := ssaapi.Parse(`struct point { int x; int y; };
struct shape { struct point origin; struct point size; };
int main() {
    struct shape s;
    s.origin.x = 1;
    s.size.y = 20;
    return s.origin.x + s.size.y;
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)

	names := map[string]bool{}
	paths := map[string]bool{}
	for _, edge := range p.Program.MemFacts().AllAliasEdges() {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr {
			continue
		}
		for _, place := range p.Program.ResolvePlaces(edge.DstID) {
			if place.Key != "" {
				names[place.Key] = true
			}
			if len(place.Path) > 0 {
				paths[strings.Join(place.Path, ".")] = true
			}
		}
	}
	require.True(t, names["origin"], "nested field origin must be resolved: %v", names)
	require.True(t, names["size"], "nested field size must be resolved: %v", names)
	require.True(t, names["x"], "leaf field x must be resolved: %v", names)
	require.True(t, names["y"], "leaf field y must be resolved: %v", names)
	require.True(t, paths["origin.x"], "path must run from the root outwards: %v", paths)
	require.True(t, paths["size.y"], "path must run from the root outwards: %v", paths)
}

func TestCFieldPlaceHasOneOffset(t *testing.T) {
	p, err := ssaapi.Parse(`struct Pair { int a; int b; };
int main() {
    struct Pair s;
    s.b = 2;
    return s.b;
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)

	found := false
	starts := map[int64]bool{}
	for _, edge := range p.Program.MemFacts().AllAliasEdges() {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr || edge.FieldKey != "b" {
			continue
		}
		for _, place := range p.Program.ResolvePlaces(edge.DstID) {
			if len(place.Path) == 0 || place.Path[len(place.Path)-1] != "b" {
				continue
			}
			require.NotEqualValues(t, 0, place.Start,
				"field b must not resolve at offset 0: %+v", place)
			starts[place.Start] = true
			found = true
		}
	}
	require.True(t, found, "field b must resolve")
	require.Len(t, starts, 1, "field b must resolve at one offset, got %v", starts)
}
