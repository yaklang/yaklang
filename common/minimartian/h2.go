package minimartian

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian/proxyutil"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

// proxyH2 proxies HTTP/2 traffic between a client connection, `cc`, and the HTTP/2 `url` assuming
// h2 is being used. Since no browsers use h2c, it's safe to assume all traffic uses TLS.
// Revision this func from martian h2 package since it was not compatible with martian modifier style
func (p *Proxy) proxyH2(connCtx context.Context, cc net.Conn, url *url.URL, ctx *Context) error {
	log.Debugf("Proxying %v with HTTP/2", url)
	conn := &utils.WriteTimeoutConn{Conn: cc, Timeout: p.limits.ClientRequestIO}
	return lowhttp.ServeHTTP2ConnectionWithContext(conn, func(streamCtx context.Context, header []byte, body io.ReadCloser) ([]byte, io.ReadCloser, error) {
		requestCtx, cancelRequest := context.WithCancel(connCtx)
		stopStreamCancel := context.AfterFunc(streamCtx, cancelRequest)
		defer cancelRequest()
		defer stopStreamCancel()
		reqBytes := bytes.NewBuffer(header)
		readCtx, cancelRead := context.WithTimeout(requestCtx, p.limits.ClientRequestIO)
		stopRead := context.AfterFunc(readCtx, func() { _ = body.Close() })
		_, err := io.Copy(reqBytes, body)
		stopRead()
		readErr := readCtx.Err()
		cancelRead()
		if readErr != nil {
			return nil, nil, readErr
		}
		if err != nil {
			return nil, nil, err
		}
		req, err := utils.ReadHTTPRequestFromBytes(reqBytes.Bytes())
		if err != nil {
			return nil, nil, err
		}
		finishRequest := bindRequestLifetime(req, requestCtx)
		defer finishRequest()
		inherit := func(i string) {
			v := ctx.GetSessionValue(i)
			httpctx.SetContextValueInfoFromRequest(req, i, v)
		}
		inherit(httpctx.REQUEST_CONTEXT_KEY_ConnectedTo)
		inherit(httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort)
		inherit(httpctx.REQUEST_CONTEXT_KEY_ConnectedToHost)
		inherit(httpctx.REQUEST_CONTEXT_KEY_ViaConnect)
		applyBrowserInstance(req, ctx)
		httpctx.SetMITMConnectionID(req, ctx.Session().ID())
		// HTTP/2 均在 CONNECT 隧道内，必为 HTTPS；直接 SetRequestHTTPS，无需 inherit ConnectToHTTPS
		httpctx.SetRequestHTTPS(req, true)
		httpctx.SetPluginContext(req, consts.NewPluginContext())
		if req.URL != nil {
			req.URL.Scheme = "https"
		}
		if err := p.reqmod.ModifyRequest(req); err != nil {
			log.Errorf("mitm: error modifying request: %v", err)
			proxyutil.Warning(req.Header, err)
			return nil, nil, err
		}
		if httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_IsDropped) {
			return []byte(`HTTP/2 200 OK
Content-Type: text/html
`), io.NopCloser(bytes.NewBufferString(proxyutil.GetPrettyErrorRsp("请求被用户丢弃"))), nil
		} else {
			rsp, err := p.execLowhttp(ctx, req)
			if err != nil {
				httpctx.GetUpstreamObserver(req).Notify(httpctx.UpstreamEvent{Phase: httpctx.UpstreamFailed, Err: err})
				if requestCtx.Err() != nil {
					return nil, nil, requestCtx.Err()
				}
				status := http.StatusBadGateway
				if netx.IsTCPConnectionLimit(err) {
					status = http.StatusServiceUnavailable
				} else if errors.Is(err, context.DeadlineExceeded) {
					status = http.StatusGatewayTimeout
				}
				rsp = proxyutil.NewResponse(status, http.NoBody, req)
			} else {
				httpctx.SetUpstreamRoundTripSucceeded(req, true)
			}
			defer func() {
				if rsp != nil && rsp.Body != nil {
					rsp.Body.Close()
				}
			}()

			if err := p.resmod.ModifyResponse(rsp); err != nil {
				log.Errorf("mitm: error modifying response: %v", err)
				proxyutil.Warning(req.Header, err)
				return nil, nil, err
			}

			rspBytes, err := utils.DumpHTTPResponse(rsp, true)
			if err != nil {
				return nil, nil, err
			}
			header, body := lowhttp.SplitHTTPPacketFast(rspBytes)
			return []byte(header), io.NopCloser(bytes.NewBuffer(body)), nil
		}
	}, lowhttp.HTTP2ServerTimeouts{Preface: p.limits.ClientHandshake, FlowControl: p.limits.ClientRequestIO})
}
