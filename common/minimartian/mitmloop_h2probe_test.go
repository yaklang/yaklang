package minimartian

import "testing"

func TestOfferH2ToClientUsesRealRequestProtocol(t *testing.T) {
	proxy := NewProxy()
	const origin = "example.invalid:443"
	if proxy.offerH2ToClient(origin) {
		t.Fatal("HTTP/2 advertised while disabled")
	}
	proxy.SetH2(true)
	if !proxy.offerH2ToClient(origin) {
		t.Fatal("new origin should be able to negotiate HTTP/2")
	}
	proxy.h2Cache.Store(origin, false)
	if proxy.offerH2ToClient(origin) {
		t.Fatal("HTTP/2 still advertised after a real request downgraded")
	}
}
