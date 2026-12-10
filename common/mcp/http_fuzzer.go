package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/go-viper/mapstructure/v2"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func init() {
	AddGlobalToolSet("http_fuzzer",
		WithTool(mcp.NewTool("http_fuzzer",
			mcp.WithDescription("Send HTTP requests directly from the backend, with optional fuzztag expansion. This immediately sends network traffic; it does not create, activate or execute a Yakit Web Fuzzer tab. For a visible multi-step flow use create_web_fuzzer_group/create_web_fuzzer_tabs and then execute_web_fuzzer_tab. Returns one JSON text content entry per response with host, request, response, durationMs and firstByteDurationMs; failures include ok=false and err. Stream failures may also produce a plain [Error] text entry, and no output produces a [System] text entry. Inspect individual entries, not just tool-call success."+webFuzzerExampleDescription("http_fuzzer")),
			mcp.WithString("request",
				mcp.Description("Complete HTTP request including request line, Host header and CRLF separator; encode line breaks as \\r\\n in JSON. Fuzztags are expanded only when fuzzTagMode=standard."),
				mcp.Required(),
			),
			mcp.WithNumber("concurrent",
				mcp.Description("Maximum concurrent requests, a positive integer; defaults to 20. This limits parallelism, not the total generated request count."),
				mcp.Default(20),
				mcp.Min(1),
			),
			mcp.WithBool("isHttps",
				mcp.Description("Indicates if the request should use HTTPS"),
				mcp.Required(),
			),
			mcp.WithBool("isGmTls",
				mcp.Description("Indicates if the request should use GM TLS (Chinese cryptographic standard)"),
			),
			mcp.WithBool("randomJA3",
				mcp.Description("Randomize the JA3 TLS fingerprint on each request to bypass WAF/bot detection (e.g. Akamai)"),
			),
			mcp.WithString("sni",
				mcp.Description("Override the TLS SNI (Server Name Indication) hostname"),
			),
			mcp.WithBool("overwriteSNI",
				mcp.Description("Force the specified SNI value even when it conflicts with the Host header"),
			),
			mcp.WithString("fuzzTagMode",
				mcp.Description("close sends the request without expanding fuzztags; standard expands them and can produce multiple requests. Required: choose close for a literal single request."),
				mcp.Enum("close", "standard"),
				mcp.Required(),
			),
			mcp.WithString("proxy",
				mcp.Description("Proxy for the request. e.g. http://127.0.0.1:1080"),
			),
			mcp.WithNumber("perRequestTimeoutSeconds",
				mcp.Description("Timeout in seconds for each HTTP request, not the whole batch; omitted or 0 uses the backend default of 10 seconds"),
				mcp.Min(0),
			),
			mcp.WithBool("noSystemProxy",
				mcp.Description("Disables the use of system proxy"),
			),
			mcp.WithString("actualAddr",
				mcp.Description("Actual Address to send, if not set, use Host Header as target"),
			),
			mcp.WithBool("noFollowRedirect",
				mcp.Description("Disables following redirects"),
			),
			mcp.WithNumber("redirectTimes",
				mcp.Description("Maximum number of redirects to follow"),
				mcp.Min(0),
			),
			mcp.WithBool("noFixContentLength",
				mcp.Description("Disables automatic fixing response, such as Content-Length header"),
			),
			mcp.WithString("responseCharset",
				mcp.Description("Charset to use for the response. e.g. gb18030"),
			),
			mcp.WithStringArray("dnsServers",
				mcp.Description("Custom DNS servers to use for the request. e.g. 8.8.8.8"),
			),
			mcp.WithStructArray("etcHosts", []mcp.PropertyOption{mcp.Description("Per-call hostname-to-IP overrides, without modifying the operating system hosts file")},
				mcp.WithString("key", mcp.Description("Hostname to resolve, e.g. example.test")),
				mcp.WithString("value", mcp.Description("IP address to use for this hostname, e.g. 127.0.0.1")),
			),
			mcp.WithNumber("repeatTimes",
				mcp.Description("Total repetitions per generated request; omitted or 1 sends each request once. Values greater than 1 require fuzzTagMode=standard. close preserves the literal request and only supports a single send."),
				mcp.Default(1),
				mcp.Min(1),
			),
			mcp.WithStringArray("batchTarget",
				mcp.Description("Optional target URLs, one per element, e.g. [\"http://example.test\", \"https://other.test\"]. With batchTargetFile=true, instead supply one backend-local file path in this array."),
			),
			mcp.WithBool("batchTargetFile",
				mcp.Description("True reads newline-separated targets from the backend-local file named in batchTarget; false (default) treats batchTarget as target URLs. The path is on the MCP server, not the caller's machine."),
			),
			mcp.WithBool("disableUseConnPool",
				mcp.Description("Disables the use of connection pool"),
			),
		), handleHTTPFuzzer),
		webFuzzerTools(),
	)
}

func handleHTTPFuzzer(s *MCPServer) server.ToolHandlerFunc {
	return func(
		ctx context.Context,
		request mcp.CallToolRequest,
	) (*mcp.CallToolResult, error) {
		var req ypb.FuzzerRequest
		decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
			DecodeHook: decodeHook,
			Result:     &req,
		})
		if err != nil {
			return nil, utils.Wrap(err, "BUG: new map structure decoder error")
		}
		err = decoder.Decode(request.Params.Arguments)
		if err != nil {
			return nil, utils.Wrap(err, "invalid argument")
		}
		// The gRPC fuzzer implements repetition by prepending a fuzztag. Do not
		// let that internal tag become part of a literal HTTP request's method.
		if req.FuzzTagMode == "close" {
			if req.RepeatTimes > 1 {
				return nil, utils.Error("repeatTimes greater than 1 requires fuzzTagMode=standard; close only supports a single send")
			}
			req.RepeatTimes = 0
		}
		var progressToken mcp.ProgressToken
		meta := request.Params.Meta
		if meta != nil {
			progressToken = meta.ProgressToken
		}
		stream, err := s.grpcClient.HTTPFuzzer(ctx, &req)
		if err != nil {
			return nil, utils.Wrap(err, "failed to start http fuzzer")
		}
		req.DisableHotPatch = true

		results := make([]any, 0, 4)
		for {
			rsp, err := stream.Recv()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					results = append(results, mcp.TextContent{
						Type: "text",
						Text: fmt.Sprintf("[Error] %v", err),
					})
				}
				break
			}
			m := map[string]any{
				"host":                rsp.Host,
				"request":             string(rsp.RequestRaw),
				"response":            string(rsp.ResponseRaw),
				"durationMs":          rsp.TotalDurationMs,
				"firstByteDurationMs": rsp.FirstByteDurationMs,
			}
			if rsp.Discard {
				m["discard"] = true
			}
			if !rsp.Ok {
				m["ok"] = false
				m["err"] = rsp.Reason
			}
			if len(rsp.Payloads) > 0 {
				m["payloads"] = rsp.Payloads
			}
			if rsp.IsTooLargeResponse {
				m["isTooLargeResponse"] = true
				m["large_response_header_file"] = rsp.TooLargeResponseHeaderFile
				m["large_response_body_file"] = rsp.TooLargeResponseBodyFile
			}
			contentBytes, err := json.Marshal(m)
			content := string(contentBytes)
			if err == nil {
				results = append(results, mcp.TextContent{
					Type: "text",
					Text: content,
				})
				s.notificationServer(ctx).SendNotificationToClient("http_fuzzer/info", map[string]any{
					"content":       content,
					"progressToken": progressToken,
				})
			}

		}
		if len(results) == 0 {
			results = append(results, mcp.TextContent{
				Type: "text",
				Text: "[System] HTTP Fuzzer completed with no output",
			})
		}

		return NewCommonCallToolResult(results)
	}
}
