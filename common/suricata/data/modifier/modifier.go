package modifier

type Modifier uint32

const (
	Default Modifier = iota

	// http req
	HTTPUri
	HTTPUriRaw
	HTTPMethod
	HTTPRequestLine
	HTTPRequestBody
	HTTPUserAgent
	HTTPHost
	HTTPHostRaw
	HTTPAccept
	HTTPAcceptLang
	HTTPAcceptEnc
	HTTPReferer
	HTTPRequestHeader

	// http resp
	HTTPStatMsg
	HTTPStatCode
	HTTPResponseLine
	HTTPResponseBody
	HTTPServer
	HTTPLocation
	HTTPResponseHeader

	// http common
	HTTPHeader
	HTTPHeaderRaw
	HTTPCookie
	HTTPConnection
	FileData
	HTTPContentType
	HTTPContentLen
	HTTPStart
	HTTPProtocol
	HTTPHeaderNames

	// DNS
	DNSQuery

	// IP
	IPv4HDR
	IPv6HDR

	// TCP
	TCPHDR

	// UDP
	UDPHDR

	// ICMP
	ICMPV4HDR
	ICMPV6HDR

	// TLS
	TLSCertSubject
	TLSCertIssuer
	TLSCertSerial
	TLSCertFingerprint
	TLSCerts
	TLSSNI
	TLSRandom
	TLSRandomTime
	TLSRandomBytes

	// JA3
	JA3Hash
	JA3String
	JA3SHash
	JA3SString

	// Base64
	Base64Data

	// SSH
	SSHProto
	SSHSoftware

	// File inspection
	FileMagic

	// DCE/RPC
	DCERPCStubData

	// DNS question names in requests and responses
	DNSQuestionName
)

var HTTP_REQ_ONLY = []Modifier{
	HTTPUri,
	HTTPUriRaw,
	HTTPMethod,
	HTTPRequestLine,
	HTTPRequestBody,
	HTTPUserAgent,
	HTTPHost,
	HTTPHostRaw,
	HTTPAccept,
	HTTPAcceptLang,
	HTTPAcceptEnc,
	HTTPReferer,
	HTTPRequestHeader,
}

var HTTP_RESP_ONLY = []Modifier{
	HTTPStatMsg,
	HTTPStatCode,
	HTTPResponseLine,
	HTTPResponseBody,
	HTTPServer,
	HTTPLocation,
	HTTPResponseHeader,
}

func IsHTTPModifier(mdf Modifier) bool {
	return mdf >= HTTPUri && mdf <= HTTPHeaderNames && mdf != FileData
}

// IsMultiBuffer reports whether a selection inspects individual values.
func IsMultiBuffer(mdf Modifier) bool {
	switch mdf {
	case DNSQuery, DNSQuestionName, HTTPRequestHeader, HTTPResponseHeader, TLSCerts:
		return true
	default:
		return false
	}
}
