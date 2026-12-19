package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

type rpcRequest struct {
	method string
	id     json.RawMessage
	params json.RawMessage
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func success(id json.RawMessage, result any) *rpcResponse {
	return &rpcResponse{Version: "2.0", ID: id, Result: result}
}

func failure(id json.RawMessage, code int, message string) rpcResponse {
	return rpcResponse{Version: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

func failRequest(id json.RawMessage, code int, message string) (*rpcResponse, int) {
	failed := failure(id, code, message)
	return &failed, http.StatusOK
}

var numericID = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func validID(raw json.RawMessage) bool {
	b := bytes.TrimSpace(raw)
	return len(b) > 0 && len(b) <= 256 && (b[0] == '"' || numericID.Match(b))
}

func isObject(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) >= 2 && raw[0] == '{' && raw[len(raw)-1] == '}'
}

// All input reaches parseRequest only after JSON syntax validation. Reject
// duplicate envelope members rather than choosing an ambiguous method or ID.
// The tool is responsible for validation of its own domain arguments.
func parseRequest(raw []byte) (rpcRequest, error) {
	if !isObject(raw) {
		return rpcRequest{}, errors.New("request is not an object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if _, err := d.Token(); err != nil {
		return rpcRequest{}, err
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return rpcRequest{}, err
		}
		key, ok := token.(string)
		if !ok {
			return rpcRequest{}, errors.New("malformed request member")
		}
		if _, exists := fields[key]; exists {
			return rpcRequest{}, errors.New("duplicate request member")
		}
		var payload json.RawMessage
		if err := d.Decode(&payload); err != nil {
			return rpcRequest{}, err
		}
		fields[key] = payload
	}
	if _, err := d.Token(); err != nil {
		return rpcRequest{}, err
	}
	var version string
	if err := json.Unmarshal(fields["jsonrpc"], &version); err != nil || version != "2.0" {
		return rpcRequest{}, errors.New("unsupported JSON-RPC version")
	}
	var req rpcRequest
	req.id = fields["id"]
	req.params = fields["params"]
	if req.id != nil && !validID(req.id) {
		return rpcRequest{}, errors.New("invalid request ID")
	}
	if err := json.Unmarshal(fields["method"], &req.method); err != nil ||
		req.method == "" || len(req.method) > 128 || fields["result"] != nil || fields["error"] != nil {
		// This server sends no requests, so it has no pending client responses.
		return rpcRequest{}, errors.New("invalid request method")
	}
	return req, nil
}

func (h *handler) dispatch(ctx context.Context, principal Principal, version string, raw []byte, inBatch bool) (*rpcResponse, int) {
	req, err := parseRequest(raw)
	if err != nil {
		failed := failure(nil, -32600, "Invalid Request")
		return &failed, http.StatusBadRequest
	}
	if inBatch && req.method == "initialize" {
		failed := failure(req.id, -32600, "Initialize must be sent separately")
		return &failed, http.StatusBadRequest
	}
	if req.id == nil {
		// Notifications, including initialized, never execute a tool or get a
		// JSON-RPC reply. There is no session state to change or cancel.
		return nil, http.StatusAccepted
	}
	if req.params != nil && !isObject(req.params) {
		return failRequest(req.id, -32602, "Expected params object")
	}
	if ctx.Err() != nil {
		return failRequest(req.id, -32000, "MCP request deadline exceeded")
	}
	switch req.method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(req.params, &params); err != nil || params.ProtocolVersion == "" {
			return failRequest(req.id, -32602, "Expected protocolVersion in initialize")
		}
		negotiated := params.ProtocolVersion
		if !supportedProtocol(negotiated) {
			negotiated = latestProtocol
		}
		out := struct {
			ProtocolVersion string         `json:"protocolVersion"`
			Capabilities    map[string]any `json:"capabilities"`
			ServerInfo      implementation `json:"serverInfo"`
		}{negotiated, map[string]any{"tools": map[string]bool{"listChanged": false}}, h.info}
		return success(req.id, out), http.StatusOK
	case "ping":
		return success(req.id, struct{}{}), http.StatusOK
	case "tools/list":
		var params struct{ Cursor string }
		if req.params != nil {
			if err := json.Unmarshal(req.params, &params); err != nil || params.Cursor != "" {
				return failRequest(req.id, -32602, "Invalid tools cursor")
			}
		}
		return success(req.id, struct {
			Tools []toolDefinition `json:"tools"`
		}{h.tools}), http.StatusOK
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.params, &params); err != nil || !toolName.MatchString(params.Name) {
			return failRequest(req.id, -32602, "Expected a valid tool name")
		}
		tool, exists := h.toolCalls[params.Name]
		if !exists {
			return failRequest(req.id, -32602, "Unknown tool")
		}
		if params.Arguments == nil {
			params.Arguments = json.RawMessage(`{}`)
		} else if !isObject(params.Arguments) {
			return failRequest(req.id, -32602, "Expected a tool arguments object")
		}
		if !h.rate.take(time.Now()) {
			return failRequest(req.id, -32000, "Tool rate limit exceeded")
		}
		result := callTool(ctx, tool, principal, params.Arguments)
		if err := normalizeToolResult(&result, version); err != nil {
			return failRequest(req.id, -32603, "Invalid tool result")
		}
		return success(req.id, result), http.StatusOK
	default:
		return failRequest(req.id, -32601, "Method not found")
	}
}

func callTool(ctx context.Context, tool Tool, principal Principal, arguments json.RawMessage) (result ToolResult) {
	genericFailure := func() ToolResult {
		out := TextResult("Tool execution failed")
		out.IsError = true
		return out
	}
	defer func() {
		if recover() != nil {
			result = genericFailure()
		}
	}()
	result, err := tool.Call(ctx, principal, arguments)
	if err != nil {
		return genericFailure()
	}
	return result
}

func normalizeToolResult(result *ToolResult, version string) error {
	if result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil || !isObject(data) {
			return errors.New("structured tool content must be an object")
		}
		if len(data) > maxResult {
			return errors.New("structured tool content exceeds limit")
		}
		if len(result.Content) == 0 {
			result.Content = TextResult(string(data)).Content
		}
		if version == Protocol20250326 {
			result.StructuredContent = nil
		} else {
			result.StructuredContent = json.RawMessage(data)
		}
	}
	if result.Content == nil {
		result.Content = []Content{}
	}
	for _, item := range result.Content {
		if item.Type != "text" {
			return errors.New("unsupported tool content type")
		}
	}
	return nil
}

func marshalRPC(response rpcResponse) []byte {
	body, err := json.Marshal(response)
	if err == nil && len(body) <= maxResult {
		return body
	}
	body, _ = json.Marshal(failure(response.ID, -32603, "MCP response could not be encoded within the limit"))
	return body
}

func writeRPC(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (h *handler) batch(ctx context.Context, w http.ResponseWriter, principal Principal, version string, body []byte) {
	if version != Protocol20250326 {
		writeRPC(w, http.StatusBadRequest, marshalRPC(failure(nil, -32600, "This protocol version requires one JSON-RPC message per request")))
		return
	}
	var messages []json.RawMessage
	if err := json.Unmarshal(body, &messages); err != nil || len(messages) == 0 || len(messages) > maxBatch {
		writeRPC(w, http.StatusBadRequest, marshalRPC(failure(nil, -32600, "Invalid or oversized JSON-RPC batch")))
		return
	}
	// Reject initialization in a batch before dispatching any of its entries.
	for _, message := range messages {
		req, err := parseRequest(message)
		if err == nil && req.method == "initialize" {
			writeRPC(w, http.StatusBadRequest, marshalRPC(failure(req.id, -32600, "Initialize must be sent separately")))
			return
		}
	}
	var results [][]byte
	for _, message := range messages {
		result, _ := h.dispatch(ctx, principal, version, message, true)
		if result != nil {
			results = append(results, marshalRPC(*result))
		}
	}
	if len(results) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "[")
	for i, result := range results {
		if i != 0 {
			_, _ = io.WriteString(w, ",")
		}
		_, _ = w.Write(result)
	}
	_, _ = io.WriteString(w, "]")
}
