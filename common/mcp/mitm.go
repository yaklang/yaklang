package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/mitmv2"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var mitmFilterDataItemToolOptions = []mcp.ToolOption{
	mcp.WithString("matcherType", mcp.Description("Matcher type: word, regexp, glob, ...")),
	mcp.WithStringArray("group", mcp.Description("Match pattern groups")),
	mcp.WithString("ruleName", mcp.Description("Rule display name")),
}

var mitmFilterDataToolOptions = []mcp.ToolOption{
	mcp.WithStructArray("includeHostnames", []mcp.PropertyOption{mcp.Description("Hostnames to include")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("excludeHostnames", []mcp.PropertyOption{mcp.Description("Hostnames to exclude")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("includeSuffix", []mcp.PropertyOption{mcp.Description("URL suffixes to include")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("excludeSuffix", []mcp.PropertyOption{mcp.Description("URL suffixes to exclude")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("includeUri", []mcp.PropertyOption{mcp.Description("URIs to include")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("excludeUri", []mcp.PropertyOption{mcp.Description("URIs to exclude")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("excludeMethods", []mcp.PropertyOption{mcp.Description("HTTP methods to exclude")},
		mitmFilterDataItemToolOptions...),
	mcp.WithStructArray("excludeMIME", []mcp.PropertyOption{mcp.Description("Content-types to exclude")},
		mitmFilterDataItemToolOptions...),
	mcp.WithBool("filterBundledStaticJS", mcp.Description("Exclude bundled/minified .js static assets from interception (default true)")),
}

var mitmSetFilterToolOptions = []mcp.ToolOption{
	mcp.WithStruct("filterData", []mcp.PropertyOption{
		mcp.Description("MITM traffic filter rules"),
		mcp.Required(),
	}, mitmFilterDataToolOptions...),
}

var mitmContentReplacerToolOptions = []mcp.ToolOption{
	mcp.WithString("rule", mcp.Description("Match pattern (regex by default; set exactMatch for literal)")),
	mcp.WithString("result", mcp.Description("Replacement text or highlight template")),
	mcp.WithBool("noReplace", mcp.Description("Highlight only, do not replace")),
	mcp.WithString("color", mcp.Description("Highlight color")),
	mcp.WithBool("enableForRequest", mcp.Description("Apply to request")),
	mcp.WithBool("enableForResponse", mcp.Description("Apply to response")),
	mcp.WithBool("enableForHeader", mcp.Description("Apply to headers")),
	mcp.WithBool("enableForBody", mcp.Description("Apply to body")),
	mcp.WithBool("enableForURI", mcp.Description("Apply to URI")),
	mcp.WithBool("disabled", mcp.Description("Disable this replacer")),
	mcp.WithString("verboseName", mcp.Description("Display name")),
	mcp.WithBool("exactMatch", mcp.Description("Treat rule as literal text, not regex")),
	mcp.WithBool("drop", mcp.Description("Drop matched packets")),
}

var mitmSessionOption = mcp.WithString("sessionId", mcp.Description("Active MITMV2 session from list_mitm_sessions. Required when multiple proxies run in the current project. Omit with no proxy to use saved defaults."))

// Keep tool targeting separate from the existing protobuf payload. Only the
// no-session case may use the unary persistence APIs.
func mitmSessionTool[T any](call func(context.Context, *MCPServer, *mitmv2.Session, *T) (any, error), errMsg string) ToolHandlerWrapperFunc {
	type args struct {
		SessionID string
		Request   T `mapstructure:",squash"`
	}
	return unaryToolHandler(func(ctx context.Context, s *MCPServer, req *args) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, mitmControlTimeout)
		defer cancel()
		if err := s.checkMITMOpen(ctx); err != nil {
			return nil, err
		}
		return mitmv2.Sessions.WithTarget(s.mitmProject(), req.SessionID, func(session *mitmv2.Session) (any, error) {
			return call(ctx, s, session, &req.Request)
		})
	}, errMsg)
}

func init() {
	AddGlobalToolSet("mitm",
		WithTool(mcp.NewTool("list_mitm_sessions",
			mcp.WithDescription("List active MITMV2 sessions in the current project, including Yakit and MCP proxies"),
		), unaryEmptyToolHandler(func(ctx context.Context, s *MCPServer) (any, error) {
			if err := s.checkMITMOpen(ctx); err != nil {
				return nil, err
			}
			return mitmv2.Sessions.List(s.mitmProject()), nil
		}, "failed to list MITMV2 sessions")),

		WithTool(mcp.NewTool("get_mitm_filter",
			mcp.WithDescription("Read the active MITMV2 capture filter or saved defaults when no proxy is running"),
			mitmSessionOption,
		), mitmSessionTool(func(ctx context.Context, s *MCPServer, session *mitmv2.Session, req *ypb.Empty) (any, error) {
			if session == nil {
				return s.grpcClient.GetMITMFilter(ctx, req)
			}
			rsp, err := session.Execute(ctx, &ypb.MITMV2Request{RecoverContext: true})
			return &ypb.SetMITMFilterRequest{FilterData: rsp.GetFilterData()}, err
		}, "failed to get mitm filter")),

		WithTool(mcp.NewTool("set_mitm_filter",
			append([]mcp.ToolOption{
				mcp.WithDescription("Update the capture filter of a Yakit or MCP MITMV2 proxy, or save defaults if none is running"),
				mitmSessionOption,
			}, mitmSetFilterToolOptions...)...,
		), mitmSessionTool(func(ctx context.Context, s *MCPServer, session *mitmv2.Session, req *ypb.SetMITMFilterRequest) (any, error) {
			if req.GetFilterData() == nil {
				return nil, fmt.Errorf("filterData is required")
			}
			if session == nil {
				return s.grpcClient.SetMITMFilter(ctx, req)
			}
			_, err := session.Execute(ctx, &ypb.MITMV2Request{UpdateFilter: true, FilterData: req.GetFilterData()})
			return &ypb.SetMITMFilterResponse{}, err
		}, "failed to set mitm filter")),

		WithTool(mcp.NewTool("query_mitm_replacer_rules",
			mcp.WithDescription("Search saved MITM replacer rule library (not necessarily active); keyword optional"),
			mcp.WithString("keyword", mcp.Description("Fuzzy match on rule name or pattern")),
		), unaryToolHandler(func(ctx context.Context, s *MCPServer, req *ypb.QueryMITMReplacerRulesRequest) (any, error) {
			return s.grpcClient.QueryMITMReplacerRules(ctx, req)
		}, "failed to query mitm replacer rules")),

		WithTool(mcp.NewTool("get_current_rules",
			mcp.WithDescription("Read the active MITMV2 replacers or saved defaults when no proxy is running"),
			mitmSessionOption,
		), mitmSessionTool(func(ctx context.Context, s *MCPServer, session *mitmv2.Session, req *ypb.Empty) (any, error) {
			if session == nil {
				return s.grpcClient.GetCurrentRules(ctx, req)
			}
			rsp, err := session.Execute(ctx, &ypb.MITMV2Request{RecoverContext: true})
			return &ypb.MITMContentReplacers{Rules: rsp.GetReplacers()}, err
		}, "failed to get current mitm rules")),

		WithTool(mcp.NewTool("set_current_rules",
			mcp.WithDescription("Replace active MITMV2 replacers or save defaults if no proxy is running. Use get_current_rules first to preserve existing rules"),
			mitmSessionOption,
			mcp.WithStructArray("rules", []mcp.PropertyOption{
				mcp.Description("MITM content replacers"),
			}, mitmContentReplacerToolOptions...),
		), mitmSessionTool(func(ctx context.Context, s *MCPServer, session *mitmv2.Session, req *ypb.MITMContentReplacers) (any, error) {
			var err error
			if session == nil {
				_, err = s.grpcClient.SetCurrentRules(ctx, req)
			} else {
				_, err = session.Execute(ctx, &ypb.MITMV2Request{SetContentReplacers: true, Replacers: req.GetRules()})
			}
			return "set current mitm rules success", err
		}, "failed to set current mitm rules")),

		WithTool(mcp.NewTool("download_mitm_cert",
			mcp.WithDescription("Download MITM root CA PEM; install in client trust store before pointing browser proxy to start_mitm_v2"),
		), unaryEmptyToolHandler(func(ctx context.Context, s *MCPServer) (any, error) {
			return s.grpcClient.DownloadMITMCert(ctx, &ypb.Empty{})
		}, "failed to download mitm cert")),

		WithTool(mcp.NewTool("start_mitm_v2",
			mcp.WithDescription("Start MITM v2 HTTPS proxy in background (status:started). Typical flow: download_mitm_cert → set system/browser proxy to host:port → set_mitm_filter / set_current_rules"),
			mcp.WithString("host", mcp.Description("Listen address, usually 127.0.0.1")),
			mcp.WithNumber("port", mcp.Description("Listen port for HTTP/HTTPS proxy"), mcp.Required()),
			mcp.WithString("downstreamProxy", mcp.Description("Upstream proxy URL chained after MITM, e.g. http://127.0.0.1:7890")),
			mcp.WithBool("enableHttp2", mcp.Description("Terminate and forward HTTP/2")),
			mcp.WithBool("filterWebsocket", mcp.Description("Skip websocket upgrade traffic")),
			mcp.WithNumber("maxContentLength", mcp.Description("Max request/response body bytes to capture")),
			mcp.WithBool("disableSystemProxy", mcp.Description("Do not read OS HTTP_PROXY/HTTPS_PROXY for upstream")),
		), handleStartMITMV2),
	)
}

func handleStartMITMV2(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var req ypb.MITMV2Request
		if err := decodeYakRequest(request.Params.Arguments, &req); err != nil {
			return nil, err
		}
		ctx, timeoutCancel := context.WithTimeout(ctx, 30*time.Second)
		defer timeoutCancel()
		if err := s.checkMITMOpen(ctx); err != nil {
			return nil, err
		}
		summary := map[string]any{
			"host": req.GetHost(),
			"port": req.GetPort(),
		}
		bgCtx, cancel := context.WithCancel(context.Background())
		stream, err := s.grpcClient.MITMV2(bgCtx)
		if err != nil {
			cancel()
			return nil, utils.Wrap(err, "failed to start mitm v2")
		}
		session := &mitmV2Session{stream: stream, cancel: cancel, ready: make(chan struct{}), done: make(chan struct{})}
		session.onClose = func() {
			s.mitmMu.Lock()
			delete(s.mitmSessions, session)
			s.mitmMu.Unlock()
		}
		s.mitmMu.Lock()
		if s.mitmClosed {
			s.mitmMu.Unlock()
			cancel()
			return nil, fmt.Errorf("MCP server is closed")
		}
		if s.mitmSessions == nil {
			s.mitmSessions = make(map[*mitmV2Session]struct{})
		}
		s.mitmSessions[session] = struct{}{}
		s.mitmMu.Unlock()
		// Each receiver owns its log slice even when another proxy starts.
		status := &backgroundStreamStatus{Name: "start_mitm_v2", StartedAt: time.Now(), Summary: summary}
		backgroundStreams.Store(status.Name, status)
		go session.receive(status)
		if err := session.send(ctx, &req); err != nil {
			return nil, utils.Wrap(err, "failed to send mitm v2 request")
		}
		if err := session.waitReady(ctx); err != nil {
			session.stop(err)
			return nil, utils.Wrap(err, "failed to start mitm v2")
		}
		return NewCommonCallToolResult(map[string]any{
			"sessionId": session.id,
			"status":    "started",
			"name":      "start_mitm_v2",
			"summary":   summary,
		})
	}
}
