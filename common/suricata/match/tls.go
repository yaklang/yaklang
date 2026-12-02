package match

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/data/protocol"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

type tlsProvider struct {
	PK gopacket.Packet

	// raw is the reassembled TLS record stream for one direction.
	raw             []byte
	handshakeClosed bool
	plaintextEnd    int

	// Certificate data from the leaf certificate.
	certSubject     []byte
	certIssuer      []byte
	certSerial      []byte
	certFingerprint []byte
	certLeaf        []byte
	certs           [][]byte
	certChainLen    int
	certNotBefore   time.Time
	certNotAfter    time.Time
	hasCertValidity bool

	sni         []byte
	random      []byte
	randomTime  []byte
	randomBytes []byte
	version     string
	versionRaw  uint16

	// JA3 related data.
	ja3Hash    []byte
	ja3String  []byte
	ja3sHash   []byte
	ja3sString []byte

	// Optional transactional ("=>") pair bridging client and server handshakes.
	txClient *tlsProvider
	txServer *tlsProvider
}

// newTLSProviderFromBytes parses TLS records without relying on gopacket's
// handshake decoder, which only understands ClientHello/ClientKeyExchange and
// rejects Certificate messages. Returns nil when raw does not begin with a
// plausible TLS record stream. The provider borrows raw for synchronous
// matching without cloning multi-megabyte streams; extracted fields copy their
// own small slices.
func newTLSProviderFromBytes(pk gopacket.Packet, raw []byte) *tlsProvider {
	provider := &tlsProvider{PK: pk, raw: raw}
	if !provider.parseTLSRecords() {
		return nil
	}
	return provider
}

func (t *tlsProvider) parseTLSRecords() bool {
	var handshake []byte
	data := t.raw
	valid := false
	handshakeClosed := false
	plaintextEnd := 0
	consumed := 0
	for len(data) >= 5 {
		contentType := data[0]
		length := int(binary.BigEndian.Uint16(data[3:5]))
		if contentType < 20 || contentType > 23 || length == 0 || 5+length > len(data) {
			if valid && (contentType == 20 || contentType == 23) && data[1] == 0x03 && data[2] <= 0x04 {
				handshakeClosed = true
			}
			break
		}
		valid = true
		switch contentType {
		case 20, 23:
			// Handshake messages after ChangeCipherSpec or ApplicationData are
			// encrypted and must not be interpreted as certificate/handshake plaintext.
			handshakeClosed = true
		case 22:
			if !handshakeClosed {
				handshake = append(handshake, data[5:5+length]...)
			}
		}
		consumed += 5 + length
		if !handshakeClosed {
			plaintextEnd = consumed
		}
		data = data[5+length:]
	}
	if valid && !handshakeClosed {
		plaintextEnd = len(t.raw)
	}
	t.handshakeClosed = handshakeClosed
	t.plaintextEnd = plaintextEnd
	t.parseHandshakeMessages(handshake)
	return valid
}

func (t *tlsProvider) parseHandshakeMessages(data []byte) {
	for len(data) >= 4 {
		handshakeType := data[0]
		length := int(data[1])<<16 | int(data[2])<<8 | int(data[3])
		if length == 0 || 4+length > len(data) {
			return
		}
		body := data[4 : 4+length]
		switch handshakeType {
		case 1:
			t.parseClientHello(body)
		case 2:
			t.parseServerHello(body)
		case 11:
			t.parseCertificateMessage(body)
		}
		data = data[4+length:]
	}
}

func (t *tlsProvider) parseClientHello(body []byte) {
	if len(body) < 34 {
		return
	}
	version := binary.BigEndian.Uint16(body[0:2])
	t.versionRaw = version
	t.version = tlsVersionString(version)
	t.random = append([]byte(nil), body[2:34]...)
	t.randomTime = t.random[0:4]
	t.randomBytes = t.random[4:32]

	offset := 34
	if len(body) < offset+1 {
		return
	}
	sessionIDLength := int(body[offset])
	offset++
	if len(body) < offset+sessionIDLength+2 {
		return
	}
	offset += sessionIDLength
	cipherSuitesLength := int(binary.BigEndian.Uint16(body[offset : offset+2]))
	offset += 2
	if len(body) < offset+cipherSuitesLength+1 {
		return
	}
	cipherSuites := body[offset : offset+cipherSuitesLength]
	offset += cipherSuitesLength
	compressionLength := int(body[offset])
	offset++
	if len(body) < offset+compressionLength {
		return
	}
	offset += compressionLength
	var extensions []byte
	if len(body) >= offset+2 {
		extensionsLength := int(binary.BigEndian.Uint16(body[offset : offset+2]))
		offset += 2
		if len(body) < offset+extensionsLength {
			extensionsLength = len(body) - offset
		}
		extensions = body[offset : offset+extensionsLength]
	}

	var cipherIDs []string
	for index := 0; index+1 < len(cipherSuites); index += 2 {
		cs := binary.BigEndian.Uint16(cipherSuites[index : index+2])
		if isTLSGrease(cs) {
			continue
		}
		cipherIDs = append(cipherIDs, fmt.Sprintf("%d", cs))
	}

	var extensionIDs, curves, pointFormats []string
	for len(extensions) >= 4 {
		extensionType := binary.BigEndian.Uint16(extensions[0:2])
		extensionLength := int(binary.BigEndian.Uint16(extensions[2:4]))
		if len(extensions) < 4+extensionLength {
			break
		}
		extensionData := extensions[4 : 4+extensionLength]
		if !isTLSGrease(extensionType) {
			extensionIDs = append(extensionIDs, fmt.Sprintf("%d", extensionType))
		}
		switch extensionType {
		case 0:
			if name := tlsServerName(extensionData); len(name) > 0 {
				t.sni = append([]byte(nil), name...)
			}
		case 10:
			if len(extensionData) >= 2 {
				groupLength := int(binary.BigEndian.Uint16(extensionData[0:2]))
				groupData := extensionData[2:]
				for index := 0; index+1 < groupLength && index+1 < len(groupData); index += 2 {
					group := binary.BigEndian.Uint16(groupData[index : index+2])
					if isTLSGrease(group) {
						continue
					}
					curves = append(curves, fmt.Sprintf("%d", group))
				}
			}
		case 11:
			if len(extensionData) >= 1 {
				formatLength := int(extensionData[0])
				formatData := extensionData[1:]
				for index := 0; index < formatLength && index < len(formatData); index++ {
					pointFormats = append(pointFormats, fmt.Sprintf("%d", formatData[index]))
				}
			}
		}
		extensions = extensions[4+extensionLength:]
	}

	ja3 := strings.Join([]string{
		fmt.Sprintf("%d", version),
		strings.Join(cipherIDs, "-"),
		strings.Join(extensionIDs, "-"),
		strings.Join(curves, "-"),
		strings.Join(pointFormats, "-"),
	}, ",")
	t.ja3String = []byte(ja3)
	hash := md5.Sum(t.ja3String)
	t.ja3Hash = []byte(fmt.Sprintf("%x", hash))
}

func tlsServerName(data []byte) []byte {
	if len(data) < 2 {
		return nil
	}
	offset := 2
	for offset+3 <= len(data) {
		nameType := data[offset]
		nameLength := int(binary.BigEndian.Uint16(data[offset+1 : offset+3]))
		offset += 3
		if offset+nameLength > len(data) {
			return nil
		}
		if nameType == 0 {
			return data[offset : offset+nameLength]
		}
		offset += nameLength
	}
	return nil
}

// TLSBufferProvider exposes a pre-parsed TLS record stream so the stateful
// engine can parse ClientHello/ServerHello/Certificate records once per stream
// event and share them across both the prefilter and candidate rules.
type TLSBufferProvider struct {
	inner *tlsProvider
}

// ParseTLSStream parses a TLS record stream once for reuse across rules.
// Returns nil when raw does not begin with a valid TLS record stream.
func ParseTLSStream(pk gopacket.Packet, raw []byte) *TLSBufferProvider {
	inner := newTLSProviderFromBytes(pk, raw)
	if inner == nil {
		return nil
	}
	return &TLSBufferProvider{inner: inner}
}

// NewTransactionalTLSProvider pairs client and server TLS handshakes on one
// flow for Suricata 8 transactional ("=>") TLS rule evaluation.
func NewTransactionalTLSProvider(client, server *TLSBufferProvider) *TLSBufferProvider {
	if client == nil && server == nil {
		return nil
	}
	var cIn, sIn *tlsProvider
	if client != nil {
		cIn = client.inner
	}
	if server != nil {
		sIn = server.inner
	}
	merged := &tlsProvider{txClient: cIn, txServer: sIn}
	src := sIn
	if src == nil {
		src = cIn
	}
	if src != nil {
		merged.version = src.version
		merged.versionRaw = src.versionRaw
		merged.certs = src.certs
		merged.certChainLen = src.certChainLen
		merged.certNotBefore = src.certNotBefore
		merged.certNotAfter = src.certNotAfter
		merged.hasCertValidity = src.hasCertValidity
	}
	return &TLSBufferProvider{inner: merged}
}

// Get returns the extracted TLS sticky buffer for the given modifier.
func (p *TLSBufferProvider) Get(mdf modifier.Modifier) []byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.Get(mdf)
}

// GetDirected resolves mdf honoring an explicit directional disambiguator.
func (p *TLSBufferProvider) GetDirected(mdf modifier.Modifier, subDir uint8) []byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.GetDirected(mdf, subDir)
}

// GetCerts returns every DER-encoded certificate in the handshake chain.
func (p *TLSBufferProvider) GetCerts() [][]byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.certs
}

// HandshakeClosed reports whether the TLS stream has reached encrypted
// ChangeCipherSpec or ApplicationData records so plaintext handshake metadata
// cannot change on later segments.
func (p *TLSBufferProvider) HandshakeClosed() bool {
	return p != nil && p.inner != nil && p.inner.handshakeClosed
}

// PlaintextEnd returns the byte offset where plaintext TLS handshake records
// ended prior to handshake closure.
func (p *TLSBufferProvider) PlaintextEnd() int {
	if p == nil || p.inner == nil {
		return 0
	}
	return p.inner.plaintextEnd
}

func (t *tlsProvider) parseServerHello(body []byte) {
	if len(body) < 34 {
		return
	}
	legacyVersion := binary.BigEndian.Uint16(body[0:2])
	t.versionRaw = legacyVersion
	t.version = tlsVersionString(legacyVersion)
	t.random = append([]byte(nil), body[2:34]...)
	t.randomTime = t.random[0:4]
	t.randomBytes = t.random[4:32]

	offset := 34
	if len(body) < offset+1 {
		return
	}
	sessionIDLength := int(body[offset])
	offset++
	if len(body) < offset+sessionIDLength+3 {
		return
	}
	offset += sessionIDLength
	cipherSuite := binary.BigEndian.Uint16(body[offset : offset+2])
	offset += 2
	offset++ // compression method

	var extensions []byte
	if len(body) >= offset+2 {
		extensionsLength := int(binary.BigEndian.Uint16(body[offset : offset+2]))
		offset += 2
		if len(body) < offset+extensionsLength {
			extensionsLength = len(body) - offset
		}
		extensions = body[offset : offset+extensionsLength]
	}

	version := legacyVersion
	var extensionIDs []string
	for len(extensions) >= 4 {
		extensionType := binary.BigEndian.Uint16(extensions[0:2])
		extensionLength := int(binary.BigEndian.Uint16(extensions[2:4]))
		if len(extensions) < 4+extensionLength {
			break
		}
		extensionData := extensions[4 : 4+extensionLength]
		if !isTLSGrease(extensionType) {
			extensionIDs = append(extensionIDs, fmt.Sprintf("%d", extensionType))
		}
		if extensionType == 43 && len(extensionData) >= 2 {
			version = binary.BigEndian.Uint16(extensionData[0:2])
		}
		extensions = extensions[4+extensionLength:]
	}
	t.versionRaw = version
	t.version = tlsVersionString(version)

	// JA3S uses the legacy ServerHello version field.
	ja3s := fmt.Sprintf("%d,%d,%s", legacyVersion, cipherSuite, strings.Join(extensionIDs, "-"))
	t.ja3sString = []byte(ja3s)
	hash := md5.Sum(t.ja3sString)
	t.ja3sHash = []byte(fmt.Sprintf("%x", hash))
}

func isTLSGrease(v uint16) bool {
	return (v&0x0f0f) == 0x0a0a && (v>>8) == (v&0xff)
}

func (t *tlsProvider) parseCertificateMessage(body []byte) {
	certificates := tls12Certificates(body)
	if len(certificates) == 0 {
		certificates = tls13Certificates(body)
	}
	if len(certificates) == 0 {
		return
	}
	t.certs = certificates
	t.certChainLen = len(certificates)
	t.certLeaf = certificates[0]
	for _, raw := range certificates {
		certificate, err := x509.ParseCertificate(raw)
		if err != nil {
			continue
		}
		t.certSubject = formatCertificateName(certificate.Subject)
		t.certIssuer = formatCertificateName(certificate.Issuer)
		t.certSerial = formatCertificateSerial(certificate)
		t.certFingerprint = formatCertificateFingerprint(certificate)
		t.certNotBefore = certificate.NotBefore
		t.certNotAfter = certificate.NotAfter
		t.hasCertValidity = true
		return
	}
}

func tls12Certificates(body []byte) [][]byte {
	if len(body) < 3 {
		return nil
	}
	listLength := readUint24(body[0:3])
	if listLength == 0 || 3+listLength > len(body) {
		return nil
	}
	data := body[3 : 3+listLength]
	var certificates [][]byte
	for len(data) >= 3 {
		length := readUint24(data[0:3])
		data = data[3:]
		if length == 0 || length > len(data) || !looksLikeCertificate(data[:length]) {
			return nil
		}
		certificates = append(certificates, data[:length])
		data = data[length:]
	}
	if len(data) != 0 {
		return nil
	}
	return certificates
}

func tls13Certificates(body []byte) [][]byte {
	if len(body) < 4 {
		return nil
	}
	contextLength := int(body[0])
	offset := 1 + contextLength
	if len(body) < offset+3 {
		return nil
	}
	listLength := readUint24(body[offset : offset+3])
	offset += 3
	if listLength == 0 || offset+listLength > len(body) {
		return nil
	}
	end := offset + listLength
	var certificates [][]byte
	for offset+3 <= end {
		length := readUint24(body[offset : offset+3])
		offset += 3
		if length == 0 || offset+length > end || !looksLikeCertificate(body[offset:offset+length]) {
			return nil
		}
		certificates = append(certificates, body[offset:offset+length])
		offset += length
		if offset+2 > end {
			return nil
		}
		extensionLength := int(binary.BigEndian.Uint16(body[offset : offset+2]))
		offset += 2
		if offset+extensionLength > end {
			return nil
		}
		offset += extensionLength
	}
	if offset != end {
		return nil
	}
	return certificates
}

func looksLikeCertificate(data []byte) bool {
	return len(data) >= 3 && data[0] == 0x30
}

func readUint24(data []byte) int {
	return int(data[0])<<16 | int(data[1])<<8 | int(data[2])
}

func formatCertificateName(name pkix.Name) []byte {
	var parts []string
	for _, value := range name.Country {
		parts = append(parts, "C="+value)
	}
	for _, value := range name.Province {
		parts = append(parts, "ST="+value)
	}
	for _, value := range name.Locality {
		parts = append(parts, "L="+value)
	}
	for _, value := range name.Organization {
		parts = append(parts, "O="+value)
	}
	for _, value := range name.OrganizationalUnit {
		parts = append(parts, "OU="+value)
	}
	if name.CommonName != "" {
		parts = append(parts, "CN="+name.CommonName)
	}
	if name.SerialNumber != "" {
		parts = append(parts, "serialNumber="+name.SerialNumber)
	}
	return []byte(strings.Join(parts, ", "))
}

func formatCertificateSerial(certificate *x509.Certificate) []byte {
	serial := certificate.SerialNumber.Bytes()
	if len(serial) == 0 {
		return []byte("00")
	}
	// DER encodes a positive integer with a leading 0x00 when the high bit is
	// set. big.Int.Bytes strips it; Suricata's serial buffer does not.
	if serial[0]&0x80 != 0 {
		serial = append([]byte{0}, serial...)
	}
	encoded := hex.EncodeToString(serial)
	encoded = strings.ToUpper(encoded)
	var parts []string
	for index := 0; index+2 <= len(encoded); index += 2 {
		parts = append(parts, encoded[index:index+2])
	}
	return []byte(strings.Join(parts, ":"))
}

func formatCertificateFingerprint(certificate *x509.Certificate) []byte {
	sum := sha1.Sum(certificate.Raw)
	encoded := hex.EncodeToString(sum[:])
	var parts []string
	for index := 0; index+2 <= len(encoded); index += 2 {
		parts = append(parts, encoded[index:index+2])
	}
	return []byte(strings.Join(parts, ":"))
}

func tlsVersionString(version uint16) string {
	switch version {
	case protocol.TLSVersion10:
		return "1.0"
	case protocol.TLSVersion11:
		return "1.1"
	case protocol.TLSVersion12:
		return "1.2"
	case protocol.TLSVersion13:
		return "1.3"
	default:
		return ""
	}
}

func (t *tlsProvider) Get(mdf modifier.Modifier) []byte {
	return t.GetDirected(mdf, rule.SubDirAny)
}

func (t *tlsProvider) GetDirected(mdf modifier.Modifier, subDir uint8) []byte {
	if t == nil {
		return nil
	}
	if t.txClient != nil || t.txServer != nil {
		switch subDir {
		case rule.SubDirToServer:
			return t.txClient.getSingle(mdf)
		case rule.SubDirToClient:
			return t.txServer.getSingle(mdf)
		}
		switch mdf {
		case modifier.JA3Hash, modifier.JA3String, modifier.TLSSNI:
			return t.txClient.getSingle(mdf)
		case modifier.JA3SHash, modifier.JA3SString, modifier.TLSCertSubject,
			modifier.TLSCertIssuer, modifier.TLSCertSerial, modifier.TLSCertFingerprint,
			modifier.TLSCerts:
			return t.txServer.getSingle(mdf)
		default:
			if v := t.txServer.getSingle(mdf); len(v) > 0 {
				return v
			}
			return t.txClient.getSingle(mdf)
		}
	}
	if subDir == rule.SubDirToServer && len(t.ja3Hash) == 0 && len(t.sni) == 0 && len(t.ja3sHash) > 0 {
		return nil
	}
	if subDir == rule.SubDirToClient && len(t.ja3sHash) == 0 && len(t.certs) == 0 && len(t.ja3Hash) > 0 {
		return nil
	}
	return t.getSingle(mdf)
}

func (t *tlsProvider) getSingle(mdf modifier.Modifier) []byte {
	if t == nil {
		return nil
	}
	switch mdf {
	case modifier.TLSCertSubject:
		return t.certSubject
	case modifier.TLSCertIssuer:
		return t.certIssuer
	case modifier.TLSCertSerial:
		return t.certSerial
	case modifier.TLSCertFingerprint:
		return t.certFingerprint
	case modifier.TLSCerts:
		// Suricata evaluates tls.certs per certificate in the chain. The
		// matcher currently exposes the leaf certificate, which covers the
		// certificate identity rules used by ET.
		return t.certLeaf
	case modifier.TLSSNI:
		return t.sni
	case modifier.TLSRandom:
		return t.random
	case modifier.TLSRandomTime:
		return t.randomTime
	case modifier.TLSRandomBytes:
		return t.randomBytes
	case modifier.JA3Hash:
		return t.ja3Hash
	case modifier.JA3String:
		return t.ja3String
	case modifier.JA3SHash:
		return t.ja3sHash
	case modifier.JA3SString:
		return t.ja3sString
	case modifier.Default:
		return t.raw
	}
	return nil
}

func tlsParser(c *matchContext) error {
	if !c.Must(c.Rule.ContentRuleConfig != nil) {
		return fmt.Errorf("content rule config is nil")
	}
	if c.sharedTLS != nil {
		c.SetBufferProvider(c.sharedTLS.Get)
		c.SetDirectedBufferProvider(c.sharedTLS.GetDirected)
		c.Value["tls"] = c.sharedTLS
		return nil
	}
	raw := c.overridePayload
	if len(raw) == 0 {
		if c.PK == nil || c.PK.ApplicationLayer() == nil {
			c.Reject()
			return nil
		}
		raw = c.PK.ApplicationLayer().LayerContents()
	}
	provider := newTLSProviderFromBytes(c.PK, raw)
	if !c.Must(provider != nil) {
		return nil
	}
	c.SetBufferProvider(provider.Get)
	c.Value["tls"] = provider
	return nil
}

func tlsMatcher(c *matchContext) error {
	if c.Rule.ContentRuleConfig.TLSConfig == nil {
		return fmt.Errorf("TLS config is nil")
	}

	var provider *tlsProvider
	switch v := c.Value["tls"].(type) {
	case *tlsProvider:
		provider = v
	case *TLSBufferProvider:
		if v != nil {
			provider = v.inner
		}
	}
	if provider == nil {
		return fmt.Errorf("TLS provider not found or invalid")
	}

	cfg := c.Rule.ContentRuleConfig.TLSConfig

	if cfg.Version != "" {
		if provider.version == "" {
			c.Reject()
			return nil
		}
		if !c.Must(cfg.Version == provider.version) {
			return nil
		}
	}

	if cfg.CertChainLen != nil {
		if len(provider.certs) == 0 || !c.Must(cfg.CertChainLen.Match(provider.certChainLen)) {
			c.Reject()
			return nil
		}
	}

	var pktTime time.Time
	if c.PK != nil && c.PK.Metadata() != nil {
		pktTime = c.PK.Metadata().Timestamp
	}
	if pktTime.IsZero() {
		pktTime = time.Now()
	}

	if cfg.CertExpired != nil && *cfg.CertExpired {
		if !provider.hasCertValidity || !c.Must(pktTime.After(provider.certNotAfter)) {
			c.Reject()
			return nil
		}
	}

	if cfg.CertValid != nil && *cfg.CertValid {
		if !provider.hasCertValidity || !c.Must(!pktTime.Before(provider.certNotBefore) && !pktTime.After(provider.certNotAfter)) {
			c.Reject()
			return nil
		}
	}

	if cfg.JA3Hash != "" {
		if len(provider.ja3Hash) == 0 {
			c.Reject()
			return nil
		}
		if !c.Must(string(provider.ja3Hash) == cfg.JA3Hash) {
			return nil
		}
	}

	if cfg.JA3String != "" {
		if len(provider.ja3String) == 0 {
			c.Reject()
			return nil
		}
		if !c.Must(string(provider.ja3String) == cfg.JA3String) {
			return nil
		}
	}

	if cfg.JA3SHash != "" {
		if len(provider.ja3sHash) == 0 {
			c.Reject()
			return nil
		}
		if !c.Must(string(provider.ja3sHash) == cfg.JA3SHash) {
			return nil
		}
	}

	if cfg.JA3SString != "" {
		if len(provider.ja3sString) == 0 {
			c.Reject()
			return nil
		}
		if !c.Must(string(provider.ja3sString) == cfg.JA3SString) {
			return nil
		}
	}

	return nil
}
