package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/utils"
)

type StreamableHTTPMCPClient struct {
	endpoint        *url.URL
	httpClient      *http.Client
	headers         map[string]string
	requestID       atomic.Int64
	initialized     bool
	protocolVersion string
	formElicitation bool
	sessionID       string
	stateMu         sync.RWMutex
	initMu          sync.Mutex
	initRequest     *mcp.InitializeRequest

	notifications []func(mcp.JSONRPCNotification)
	notifyMu      sync.RWMutex

	streamMu          sync.Mutex
	eventStreamCancel context.CancelFunc
	done              chan struct{}
}

func NewStreamableHTTPMCPClient(
	endpoint string,
	headers ...map[string]string,
) (*StreamableHTTPMCPClient, error) {
	parsedURL, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	customHeaders := make(map[string]string)
	if len(headers) > 0 {
		for k, v := range headers[0] {
			customHeaders[k] = v
		}
	}

	return &StreamableHTTPMCPClient{
		endpoint: parsedURL,
		httpClient: &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: 60 * time.Minute,
				IdleConnTimeout:       60 * time.Minute,
				TLSHandshakeTimeout:   10 * time.Second,
			},
			Timeout: 60 * time.Minute,
		},
		headers: customHeaders,
		done:    make(chan struct{}),
	}, nil
}

func (c *StreamableHTTPMCPClient) OnNotification(
	handler func(notification mcp.JSONRPCNotification),
) {
	c.notifyMu.Lock()
	defer c.notifyMu.Unlock()
	c.notifications = append(c.notifications, handler)
}

func (c *StreamableHTTPMCPClient) applyHeaders(req *http.Request) {
	c.applySessionHeaders(req, c.snapshotState())
}

func (c *StreamableHTTPMCPClient) applySessionHeaders(req *http.Request, state streamableHTTPClientState) {
	for key, value := range c.headers {
		req.Header.Set(key, value)
	}

	req.Header.Del(mcp.HeaderSessionID)
	req.Header.Del(mcp.HeaderProtocolVersion)
	if state.sessionID != "" {
		req.Header.Set(mcp.HeaderSessionID, state.sessionID)
	}
	if state.protocolVersion != "" {
		req.Header.Set(mcp.HeaderProtocolVersion, state.protocolVersion)
	}
}

type streamableHTTPClientState struct {
	initialized     bool
	protocolVersion string
	formElicitation bool
	sessionID       string
}

func (c *StreamableHTTPMCPClient) snapshotState() streamableHTTPClientState {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()

	return streamableHTTPClientState{
		initialized:     c.initialized,
		protocolVersion: c.protocolVersion,
		formElicitation: c.formElicitation,
		sessionID:       c.sessionID,
	}
}

func (c *StreamableHTTPMCPClient) markInitialized(protocolVersion string) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	c.protocolVersion = protocolVersion
	c.initialized = true
}

func (c *StreamableHTTPMCPClient) sendRequest(
	ctx context.Context,
	method string,
	params interface{},
) (*json.RawMessage, error) {
	select {
	case <-c.done:
		return nil, fmt.Errorf("MCP client is closed")
	default:
	}
	state := c.snapshotState()
	if method == "initialize" {
		state = streamableHTTPClientState{}
	} else if !state.initialized {
		if err := c.recoverSession(ctx, ""); err != nil {
			return nil, err
		}
		state = c.snapshotState()
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	httpClient := c.httpClient
	if _, ok := ctx.Value(formElicitationKey{}).(formElicitation); ok {
		// A fixed http.Client timeout would also expire while the user is
		// answering. This invocation is bounded by its context and active timer.
		unbounded := *httpClient
		unbounded.Timeout = 0
		httpClient = &unbounded
	}
	id := c.requestID.Add(1)
	request := mcp.JSONRPCRequest{
		JSONRPC: mcp.JSONRPC_VERSION,
		ID:      id,
		Request: mcp.Request{
			Method: method,
		},
		Params: params,
	}

	requestBytes, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.endpoint.String(),
		bytes.NewReader(requestBytes),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	c.applySessionHeaders(req, state)

	resp, err := httpClient.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound && state.sessionID != "" {
		return nil, c.expiredSession(ctx, state.sessionID)
	}
	if resp.StatusCode == http.StatusOK {
		c.updateSessionFromHeaders(resp.Header, state.sessionID)
	}

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusAccepted:
		return nil, fmt.Errorf("request accepted without response")
	default:
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf(
			"request failed with status %d: %s",
			resp.StatusCode,
			body,
		)
	}

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "text/event-stream") {
		return c.readResponseFromSSE(ctx, cancel, resp.Body, id, state)
	}

	return decodeJSONRPCResponseBody(resp.Body)
}

func (c *StreamableHTTPMCPClient) sendNotification(
	ctx context.Context,
	method string,
	params interface{},
) error {
	notification := mcp.JSONRPCNotification{
		JSONRPC: mcp.JSONRPC_VERSION,
		Notification: mcp.Notification{
			Method: method,
		},
	}
	if params != nil {
		notification.Params = mcp.NotificationParams{
			AdditionalFields: map[string]interface{}{},
		}
		if p, ok := params.(map[string]interface{}); ok {
			notification.Params.AdditionalFields = p
		}
	}

	requestBytes, err := json.Marshal(notification)
	if err != nil {
		return fmt.Errorf("failed to marshal notification: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.endpoint.String(),
		bytes.NewReader(requestBytes),
	)
	if err != nil {
		return fmt.Errorf("failed to create notification request: %w", err)
	}

	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	c.applyHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send notification: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted &&
		resp.StatusCode != http.StatusOK &&
		resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf(
			"notification failed with status %d: %s",
			resp.StatusCode,
			body,
		)
	}
	return nil
}

func (c *StreamableHTTPMCPClient) Initialize(
	ctx context.Context,
	request mcp.InitializeRequest,
) (*mcp.InitializeResult, error) {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	c.initRequest = nil
	c.resetSession(true)
	result, err := c.initialize(ctx, request)
	if err == nil {
		c.initRequest = &request
	}
	return result, err
}

// Serialize handshakes. A delayed 404 from an older session must leave a
// replacement session and its event stream alone.
func (c *StreamableHTTPMCPClient) recoverSession(ctx context.Context, expiredID string) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	select {
	case <-c.done:
		return fmt.Errorf("MCP client is closed")
	default:
	}
	state := c.snapshotState()
	if state.initialized && (expiredID == "" || state.sessionID != expiredID) {
		return nil
	}
	if c.initRequest == nil {
		return fmt.Errorf("client not initialized")
	}
	c.resetSession(false)
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := c.initialize(ctx, *c.initRequest)
	return err
}

func (c *StreamableHTTPMCPClient) expiredSession(ctx context.Context, id string) error {
	if err := c.recoverSession(ctx, id); err != nil {
		return fmt.Errorf("MCP session expired (HTTP 404): %w", err)
	}
	// The original operation may have side effects. Leave the retry to its caller.
	return fmt.Errorf("MCP session expired (HTTP 404); reconnected")
}

func (c *StreamableHTTPMCPClient) initialize(ctx context.Context, request mcp.InitializeRequest) (result *mcp.InitializeResult, err error) {
	defer func() {
		if err != nil {
			// The server may have already allocated an ID before initialization failed.
			c.resetSession(true)
		}
	}()
	params := struct {
		ProtocolVersion string                 `json:"protocolVersion"`
		ClientInfo      mcp.Implementation     `json:"clientInfo"`
		Capabilities    mcp.ClientCapabilities `json:"capabilities"`
	}{
		ProtocolVersion: request.Params.ProtocolVersion,
		ClientInfo:      request.Params.ClientInfo,
		Capabilities:    request.Params.Capabilities,
	}

	response, err := c.sendRequest(ctx, "initialize", params)
	if err != nil {
		return nil, err
	}

	result = new(mcp.InitializeResult)
	if err := json.Unmarshal(*response, result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	c.stateMu.Lock()
	c.protocolVersion = result.ProtocolVersion
	c.formElicitation = request.Params.Capabilities.Elicitation != nil &&
		(result.ProtocolVersion == mcp.ProtocolVersion2025_06_18 || result.ProtocolVersion == mcp.ProtocolVersion2025_11_25)
	c.stateMu.Unlock()

	if err := c.sendNotification(ctx, "notifications/initialized", nil); err != nil {
		return nil, fmt.Errorf("failed to send initialized notification: %w", err)
	}

	c.markInitialized(result.ProtocolVersion)
	c.ensureEventStream()
	return result, nil
}

func (c *StreamableHTTPMCPClient) Ping(ctx context.Context) error {
	_, err := c.sendRequest(ctx, "ping", nil)
	return err
}

func (c *StreamableHTTPMCPClient) ListResources(
	ctx context.Context,
	request mcp.ListResourcesRequest,
) (*mcp.ListResourcesResult, error) {
	response, err := c.sendRequest(ctx, "resources/list", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.ListResourcesResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) ListResourceTemplates(
	ctx context.Context,
	request mcp.ListResourceTemplatesRequest,
) (*mcp.ListResourceTemplatesResult, error) {
	response, err := c.sendRequest(
		ctx,
		"resources/templates/list",
		request.Params,
	)
	if err != nil {
		return nil, err
	}

	var result mcp.ListResourceTemplatesResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) ReadResource(
	ctx context.Context,
	request mcp.ReadResourceRequest,
) (*mcp.ReadResourceResult, error) {
	response, err := c.sendRequest(ctx, "resources/read", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.ReadResourceResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) Subscribe(
	ctx context.Context,
	request mcp.SubscribeRequest,
) error {
	_, err := c.sendRequest(ctx, "resources/subscribe", request.Params)
	return err
}

func (c *StreamableHTTPMCPClient) Unsubscribe(
	ctx context.Context,
	request mcp.UnsubscribeRequest,
) error {
	_, err := c.sendRequest(ctx, "resources/unsubscribe", request.Params)
	return err
}

func (c *StreamableHTTPMCPClient) ListPrompts(
	ctx context.Context,
	request mcp.ListPromptsRequest,
) (*mcp.ListPromptsResult, error) {
	response, err := c.sendRequest(ctx, "prompts/list", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.ListPromptsResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) GetPrompt(
	ctx context.Context,
	request mcp.GetPromptRequest,
) (*mcp.GetPromptResult, error) {
	response, err := c.sendRequest(ctx, "prompts/get", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.GetPromptResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) ListTools(
	ctx context.Context,
	request mcp.ListToolsRequest,
) (*mcp.ListToolsResult, error) {
	response, err := c.sendRequest(ctx, "tools/list", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.ListToolsResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) CallTool(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	response, err := c.sendRequest(ctx, "tools/call", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.CallToolResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) SetLevel(
	ctx context.Context,
	request mcp.SetLevelRequest,
) error {
	_, err := c.sendRequest(ctx, "logging/setLevel", request.Params)
	return err
}

func (c *StreamableHTTPMCPClient) Complete(
	ctx context.Context,
	request mcp.CompleteRequest,
) (*mcp.CompleteResult, error) {
	response, err := c.sendRequest(ctx, "completion/complete", request.Params)
	if err != nil {
		return nil, err
	}

	var result mcp.CompleteResult
	if err := json.Unmarshal(*response, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &result, nil
}

func (c *StreamableHTTPMCPClient) Close() error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	select {
	case <-c.done:
		return nil
	default:
		close(c.done)
	}

	c.resetSession(true)
	c.httpClient.CloseIdleConnections()
	return nil
}

// Called under initMu. A 404 already retired the old ID on the server.
func (c *StreamableHTTPMCPClient) resetSession(release bool) {
	c.stopEventStream()
	state := c.snapshotState()
	c.stateMu.Lock()
	c.sessionID, c.protocolVersion, c.initialized = "", "", false
	c.stateMu.Unlock()
	if release && state.sessionID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodDelete,
			c.endpoint.String(),
			nil,
		)
		if err == nil {
			req.Header.Set("Accept", "application/json, text/event-stream")
			c.applySessionHeaders(req, state)
			resp, err := c.httpClient.Do(req)
			if err == nil {
				resp.Body.Close()
			}
		}
	}

}

func (c *StreamableHTTPMCPClient) stopEventStream() {
	c.streamMu.Lock()
	cancel := c.eventStreamCancel
	c.eventStreamCancel = nil
	c.streamMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *StreamableHTTPMCPClient) ensureEventStream() {
	state := c.snapshotState()

	c.streamMu.Lock()
	defer c.streamMu.Unlock()

	if state.sessionID == "" || c.eventStreamCancel != nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	c.eventStreamCancel = cancel

	go c.readEventStream(ctx, state)
}

func (c *StreamableHTTPMCPClient) readEventStream(ctx context.Context, state streamableHTTPClientState) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.endpoint.String(),
		nil,
	)
	if err != nil {
		return
	}

	req.Header.Set("Accept", "text/event-stream")
	c.applySessionHeaders(req, state)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		log.Debugf("streamable http event stream connect failed: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		log.Debugf(
			"streamable http event stream failed with status %d: %s",
			resp.StatusCode,
			body,
		)
		return
	}

	_ = consumeSSE(resp.Body, func(payload json.RawMessage) (bool, error) {
		c.dispatchSSEPayload(payload)
		return false, nil
	})
}

func (c *StreamableHTTPMCPClient) readResponseFromSSE(
	ctx context.Context,
	cancel context.CancelCauseFunc,
	reader io.Reader,
	expectedID int64,
	state streamableHTTPClientState,
) (*json.RawMessage, error) {
	var result *json.RawMessage
	// These requests originate at the server. A withdrawal must never cancel
	// the enclosing tools/call, even when the IDs happen to coincide.
	forms := make(map[any]context.CancelFunc)
	defer func() {
		for _, stop := range forms {
			stop()
		}
	}()

	err := consumeSSE(reader, func(payload json.RawMessage) (bool, error) {
		var base struct {
			ID     json.RawMessage `json:"id,omitempty"`
			Method string          `json:"method,omitempty"`
			Params json.RawMessage `json:"params,omitempty"`
			Result json.RawMessage `json:"result,omitempty"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error,omitempty"`
		}
		if err := json.Unmarshal(payload, &base); err != nil {
			return false, nil
		}

		if base.ID == nil {
			if base.Method == "notifications/cancelled" && len(forms) > 0 {
				var params struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(base.Params, &params) == nil {
					if key, ok := serverRequestKey(params.RequestID); ok && forms[key] != nil {
						forms[key]()
					}
				}
			}
			if state.initialized {
				c.dispatchSSEPayload(payload)
			} else {
				// An initialization notification may trigger another RPC. Let
				// this handshake finish before that RPC waits for initMu.
				go c.dispatchSSEPayload(payload)
			}
			return false, nil
		}

		if base.Method != "" {
			if base.Method == mcp.MethodElicitationCreate && state.formElicitation {
				if key, ok := serverRequestKey(base.ID); ok && forms[key] == nil {
					formCtx, stop := context.WithCancel(ctx)
					forms[key] = stop
					go func() {
						defer stop()
						if err := c.replyToForm(formCtx, base.ID, base.Params, state); err != nil && formCtx.Err() == nil {
							cancel(err)
						}
					}()
				}
			}
			return false, nil
		}

		var id int64
		if err := json.Unmarshal(base.ID, &id); err != nil || id != expectedID {
			return false, nil
		}

		if base.Error != nil {
			return true, errors.New(base.Error.Message)
		}

		result = &base.Result
		return true, nil
	})
	if cause := context.Cause(ctx); cause != nil {
		return nil, fmt.Errorf("failed to read SSE response: %w", cause)
	}
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("no response received for request %d", expectedID)
	}
	return result, nil
}

func (c *StreamableHTTPMCPClient) dispatchSSEPayload(payload json.RawMessage) {
	var base struct {
		ID *int64 `json:"id,omitempty"`
	}
	if err := json.Unmarshal(payload, &base); err != nil {
		return
	}
	if base.ID != nil {
		return
	}

	var notification mcp.JSONRPCNotification
	if err := json.Unmarshal(payload, &notification); err != nil {
		return
	}

	c.notifyMu.RLock()
	defer c.notifyMu.RUnlock()

	for _, handler := range c.notifications {
		handler(notification)
	}
}

func (c *StreamableHTTPMCPClient) updateSessionFromHeaders(header http.Header, previous string) {
	sessionID := header.Get(mcp.HeaderSessionID)
	if sessionID == "" {
		sessionID = header.Get(mcp.LegacyHeaderSessionID)
	}
	if sessionID == "" {
		return
	}

	c.stateMu.Lock()
	if c.sessionID == previous {
		c.sessionID = sessionID
	}
	c.stateMu.Unlock()
}

func decodeJSONRPCResponseBody(reader io.Reader) (*json.RawMessage, error) {
	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}

	var response struct {
		Result json.RawMessage `json:"result,omitempty"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error,omitempty"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	if response.Error != nil {
		return nil, errors.New(response.Error.Message)
	}

	return &response.Result, nil
}

func consumeSSE(
	reader io.Reader,
	onMessage func(json.RawMessage) (bool, error),
) error {
	bufReader := bufio.NewReader(reader)
	var dataLines []string

	flushEvent := func() (bool, error) {
		if len(dataLines) == 0 {
			return false, nil
		}
		payload := json.RawMessage(strings.Join(dataLines, "\n"))
		dataLines = nil
		return onMessage(payload)
	}

	for {
		content, err := utils.BufioReadLine(bufReader)
		if err != nil {
			if err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF) {
				_, flushErr := flushEvent()
				return flushErr
			}
			return err
		}

		line := string(content)
		if line == "" {
			done, err := flushEvent()
			if done || err != nil {
				return err
			}
			continue
		}

		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(
				dataLines,
				strings.TrimSpace(strings.TrimPrefix(line, "data:")),
			)
		}
	}
}
