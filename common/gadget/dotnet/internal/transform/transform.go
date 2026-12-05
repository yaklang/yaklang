// Data transformation utilities.
package transform

import (
	crand "crypto/rand"
	"math"
	"math/big"
	"math/rand"
	"net/url"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

// ShuffleURLParameters will take a URL or path with URL parameters and extract the query parameters and cryptographically shuffle the parameters.
func ShuffleURLParameters(request string) string {
	p, err := url.Parse(request)
	if err != nil {
		if !testing.Testing() {
			output.PrintfFrameworkError("Could not parse URL: %s", err.Error())
		}

		return ""
	}
	// this feels a bit hacky, but net/url.Values is a map[string][]string which has some side effects:
	// the map is "randomized" already but if there are multiple of the same parameters they will be
	// returned together in order since the slice is not randomized. My solution to actually randomize
	// the whole thing is to split the raw values into an []string and then shuffle that.

	b, _ := crand.Int(crand.Reader, big.NewInt(math.MaxInt64))
	r := rand.New(rand.NewSource(b.Int64()))
	a := []string{}
	for key, value := range p.Query() {
		for _, v := range value {
			a = append(a, key+`=`+v)
		}
	}
	r.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] })
	p.RawQuery = strings.Join(a, "&")

	return p.String()
}

// A path join that chooses its separator based on what is already present in the given parts rather
// than what OS it is currently running under.
func UniversalPathJoin(parts ...string) string {
	if len(parts) == 0 {
		return ""
	}

	sep := "/"
	for _, p := range parts {
		if strings.Contains(p, "\\") {
			sep = "\\"

			break
		}
	}

	for i, p := range parts {
		if i == 0 {
			// keep the root
			parts[i] = strings.TrimRight(p, "/\\")

			continue
		}
		parts[i] = strings.Trim(p, "/\\")
	}

	return strings.Join(parts, sep)
}
