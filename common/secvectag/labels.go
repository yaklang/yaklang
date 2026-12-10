package secvectag

import "strings"

// payloadClassTag maps secvec payload class names to the stable tag slug used
// in schema.HTTPFlow.Tags (always prefixed with TagPrefix).
var payloadClassTag = map[string]string{
	"AtkSQLi":               "sqli",
	"AtkXSS":                "xss",
	"AtkCMDi":               "cmdi",
	"AtkPathTraversal":      "path-traversal",
	"AtkSSTI":               "ssti",
	"AtkSSRF":               "ssrf",
	"AtkDeserialization":    "deser",
	"AtkJNDI":               "jndi",
	"AtkXXE":                "xxe",
	"AtkCodeWebShell":       "webshell",
	"AtkNoSQLiLDAPi":        "nosql-ldap",
	"AtkCRLF":               "crlf",
	"AtkOpenRedirect":       "open-redirect",
	"AtkAuthTamper":         "auth-tamper",
	"AtkPromptInjection":    "prompt-inj",
	"SuspiciousObfuscation": "obfusc",
	"ReconScannerProbe":     "recon-probe",
}

// responseClassTag maps secvec ResponseClass names to tags. Only the leak /
// abnormal classes can produce tags; normal classes never do.
var responseClassTag = map[string]string{
	"RespStackTraceLeak":   "resp:stack-trace",
	"RespSecretConfigLeak": "resp:secret-leak",
	"RespDirListing":       "resp:dir-listing",
	"RespCmdEcho":          "resp:cmd-echo",
	"RespAbnormalDump":     "resp:abnormal-dump",
}

// trafficClassTag maps secvec TrafficClass names to tags. Only the abnormal
// classes can produce tags; TfcNormal* never do.
var trafficClassTag = map[string]string{
	"TfcExploitSucceeded": "tfc:exploit-succeeded",
	"TfcExploitBlocked":   "tfc:exploit-blocked",
	"TfcReconScan":        "tfc:recon-scan",
	"TfcCredentialBrute":  "tfc:brute",
	"TfcSensitiveLeak":    "tfc:sensitive-leak",
	"TfcAIAgentProbe":     "tfc:ai-probe",
}

// requestClassTag maps secvec RequestClass names to tags. Only emitted when
// IncludeRoleTags is enabled, except for the attack classes (ReqDebugMetadata)
// which are always reported because they carry a CWE.
var requestClassTag = map[string]string{
	"ReqAuthLogin":     "req:login",
	"ReqAdminControl":  "req:admin",
	"ReqDataQuery":     "req:query",
	"ReqBulkExport":    "req:export",
	"ReqFileUpload":    "req:upload",
	"ReqDebugMetadata": "req:debug-probe",
	"ReqWebhookRPC":    "req:rpc",
	"ReqStaticAsset":   "req:static",
}

// slugFromClass derives a kebab-case slug from a secvec class name so that new
// attack classes still produce deterministic, prefixed tags.
func slugFromClass(class string) string {
	class = strings.TrimSpace(class)
	class = strings.TrimPrefix(class, "Atk")
	if class == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(class) + 4)
	for i := 0; i < len(class); i++ {
		ch := class[i]
		if ch >= 'A' && ch <= 'Z' {
			if i > 0 {
				prev := class[i-1]
				nextLower := i+1 < len(class) && class[i+1] >= 'a' && class[i+1] <= 'z'
				prevUpper := prev >= 'A' && prev <= 'Z'
				if !prevUpper || nextLower {
					b.WriteByte('-')
				}
			}
			b.WriteByte(ch - 'A' + 'a')
			continue
		}
		if ch == '_' || ch == ' ' {
			b.WriteByte('-')
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// payloadTag returns the prefixed tag for a payload prediction.
func payloadTag(label string) string {
	if slug, ok := payloadClassTag[label]; ok {
		return TagPrefix + slug
	}
	return TagPrefix + slugFromClass(label)
}

// flowTag returns the prefixed tag for a request/response/traffic class.
func flowTag(class string, table map[string]string) (string, bool) {
	if slug, ok := table[class]; ok {
		return TagPrefix + slug, true
	}
	return "", false
}

// cweTag renders "CWE-89" into "secvec:CWE-89".
func cweTag(cwe string) string {
	cwe = strings.TrimSpace(cwe)
	if cwe == "" {
		return ""
	}
	return TagPrefix + strings.ToUpper(cwe)
}
