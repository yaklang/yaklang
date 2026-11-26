package ssa

import "os"

// closedBodyReleaseEnabled reports whether a closed body may drop its scope
// tables at the chunk checkpoint. The body stays reloadable by id, so the
// variables/versions/scopes are the only state that leaves.
//
// Measured on the utils target: the IR delta (-189 codes) is smaller than the
// run-to-run control drift (+541) and the risk set is unchanged. On the
// yaklang self-scan it lowers every batch floor by 0.13-0.48 GB and lets batch
// 12 finish (peak 14.24 GB instead of being killed at pre_flush).
//
// Set YAK_SSA_CLOSED_BODY_RELEASE=0 to keep every body resident.
func closedBodyReleaseEnabled() bool {
	return os.Getenv("YAK_SSA_CLOSED_BODY_RELEASE") != "0"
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
