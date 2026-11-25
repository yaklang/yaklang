package ssa

import "os"

// closedBodyReleaseEnabled gates dropping the scope tables of a body that can no
// longer receive instructions. It is the per-function half of the two-pass body
// release: the body stays reloadable by id, the variables/versions/scopes go.
func closedBodyReleaseEnabled() bool {
	return os.Getenv("YAK_SSA_CLOSED_BODY_RELEASE") == "1"
}

// releaseClosedBodyScopes drops the body scopes of every closed function in the
// chunk. The decision mirrors detachFinishedBodyScopes, but runs at the chunk
// checkpoint instead of the batch barrier, so a large unit releases while it is
// still building instead of holding every body until the end.
func (c *drainBodyChunk) releaseClosedBodyScopes() int {
	if c == nil || c.prog == nil || !closedBodyReleaseEnabled() {
		return 0
	}
	released := 0
	for _, fn := range c.batch {
		if fn == nil || fn.IsExtern() || fn.bodyScopesDetached || !fn.IsBodyClosed() {
			continue
		}
		if functionScopeRetainsCapture(c.prog, fn) {
			// A capture keeps the scope; dropping the uncaptured names still
			// releases the sibling versions the capture does not use.
			dropUncapturedScopeNames(c.prog, fn)
			continue
		}
		if isLiveContainerFunction(fn) {
			continue
		}
		clearFunctionBodyScopes(c.prog, fn)
		fn.bodyScopesDetached = true
		fn.builder = nil
		released++
	}
	return released
}
