package minimartian

// strongHostLocalAddrFromCtx extracts the strong-host local address from the
// connection context, when strong host mode is enabled.
func strongHostLocalAddrFromCtx(ctx *Context) string {
	if ctx != nil && ctx.GetSessionBoolValue("StrongHostMode") {
		return ctx.GetSessionStringValue("StrongHostLocalAddr")
	}
	return ""
}

// offerH2ToClient uses the protocol learned from real requests. For a new
// origin the first request can negotiate HTTP/2 or fall back to HTTP/1.1.
func (p *Proxy) offerH2ToClient(origin string) bool {
	if !p.http2 {
		return false
	}
	if cached, ok := p.h2Cache.Load(origin); ok {
		return cached.(bool)
	}
	return true
}
