package syntaxflow_scan

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileBinaryProject builds every program of the binary frontend for the
// project. ssa_compile registers it because that package owns the lifters
// (reify for native inputs, the Java decompiler for archives). syntaxflow_scan
// cannot import ssa_compile: the import cycle runs the other way.
//
// When it is nil, this package was built without a binary frontend and a scan
// that requests one fails with a clear error instead of silently skipping the
// binary inputs.
var CompileBinaryProject func(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, error)

// WithAllBinary requests the binary frontend in addition to the source kind.
//
// Default false keeps the requested kinds exactly as configured, so an omitted
// flag never changes the historical source-only run. When enabled it appends
// binary to the request; an explicit config that already asked for binary is
// not duplicated.
func WithAllBinary(enabled bool) ssaconfig.Option {
	return func(c *ssaconfig.Config) error {
		if c == nil || !enabled {
			return nil
		}
		kinds := c.GetFrontendKinds()
		for _, kind := range kinds {
			if kind == ssaconfig.FrontendKindBinary {
				return nil
			}
		}
		c.SetFrontendKinds(append(kinds, ssaconfig.FrontendKindBinary)...)
		return nil
	}
}
