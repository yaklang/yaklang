package httptpl

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
)

func TestHTTPTpl_ExtractorDerivedVariableUpdatesNextRequest(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []string
	)
	host, port := utils.DebugMockHTTPHandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		requests = append(requests, request.Method+" "+request.URL.RequestURI())
		mu.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/upload":
			_, _ = writer.Write([]byte(`{"resourceUuid":"extracted123"}`))
		case "/extracted123":
			_, _ = writer.Write([]byte(`uploaded`))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	addr := fmt.Sprintf("http://%s:%d", host, port)
	tmpl := `
id: WebFuzzer-Template-extractor-variable
info:
  name: extractor derived variable
  author: test
  severity: low
variables:
  payload1: '@fuzztag{{params(data_0)}}'
http:
- raw:
  - |-
    POST /upload HTTP/1.1
    Host: {{Hostname}}

  - |-
    GET /{{payload1}} HTTP/1.1
    Host: {{Hostname}}
  max-redirects: 3
  extractors:
  - id: 1
    name: data_0
    scope: body
    type: kval
    kval:
    - resourceUuid
`
	ytpl, err := CreateYakTemplateFromNucleiTemplateRaw(tmpl)
	require.NoError(t, err)

	_, err = ytpl.ExecWithUrl(addr, NewConfig())
	require.NoError(t, err)

	mu.Lock()
	got := append([]string(nil), requests...)
	mu.Unlock()
	require.Len(t, got, 2)
	require.Equal(t, "POST /upload", got[0])
	require.Equal(t, "GET /extracted123", got[1])

}
