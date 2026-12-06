package encryption

import "crypto/tls"

// PermissiveCipherSuites returns every TLS 1.0-1.2 cipher suite crypto/tls implements, including the
// ones Go no longer enables by default (static RSA key exchange, CBC-SHA1, 3DES, RC4). go-exploit
// talks to targets whose TLS stack we do not control, so listeners and clients must stay permissive.
// It replaces GODEBUG=tlsrsakex=1, which Go 1.27 removed. TLS 1.3 suites are not configurable and
// are unaffected.
//
// Setting this list changes the TLS ClientHello fingerprint of the framework: it advertises more suites
// than a default Go client. We should consider how to improve that in the future.
func PermissiveCipherSuites() []uint16 {
	secure := tls.CipherSuites()
	insecure := tls.InsecureCipherSuites()
	suites := make([]uint16, 0, len(secure)+len(insecure))
	seen := make(map[uint16]bool, len(secure)+len(insecure))
	// secure suites first so modern peers keep negotiating ECDHE
	for _, list := range [][]*tls.CipherSuite{secure, insecure} {
		for _, suite := range list {
			if seen[suite.ID] {
				continue
			}
			seen[suite.ID] = true
			suites = append(suites, suite.ID)
		}
	}

	return suites
}
