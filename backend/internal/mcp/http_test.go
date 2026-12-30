package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const initRequest = `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
const listRequest = `{"jsonrpc":"2.0","id":9,"method":"tools/list"}`
const callRequest = `{"jsonrpc":"2.0","id":"42","method":"tools/call","params":{"name":"example","arguments":{"value":7}}}`
const notifyRequest = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

func exampleHandler(tb testing.TB, count *int) http.Handler {
	tb.Helper()
	h, err := NewHandler(Config{
		Authenticate: func(_ context.Context, token string) (Principal, error) {
			switch token {
			case "synthetic-secret":
				return Principal{UserID: 36, Login: "test-client"}, nil
			case "backend-down":
				return Principal{}, ErrUnavailable
			case "empty-principal":
				return Principal{}, nil
			default:
				return Principal{}, errors.New("private credential failure")
			}
		},
		AllowedOrigins: []string{"http://127.0.0.1:8080"},
		Tools: []Tool{{
			Name:        "example",
			Description: "Synthetic fixture",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"value":{"type":"integer"}}}`),
			Call: func(_ context.Context, p Principal, raw json.RawMessage) (ToolResult, error) {
				(*count)++
				var args struct{ Value int }
				if err := json.Unmarshal(raw, &args); err != nil {
					out := TextResult("Invalid value")
					out.IsError = true
					return out, nil
				}
				if args.Value == 0 {
					return ToolResult{}, errors.New("private DB connection failure")
				}
				return ToolResult{StructuredContent: map[string]int64{"owner": p.UserID, "value": int64(args.Value)}}, nil
			},
		}},
	})
	if err != nil {
		tb.Fatal(err)
	}
	return h
}

func postRequest(ctx context.Context, body string) *http.Request {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer synthetic-secret")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	return r
}

func invoke(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func requireCode(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status=%d want %d; body=%s", w.Code, code, w.Body)
	}
}

func requireRPCError(t *testing.T, w *httptest.ResponseRecorder, code int, id string) {
	t.Helper()
	var response struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Version != "2.0" ||
		response.Error == nil || response.Error.Code != code || string(response.ID) != id {
		t.Fatalf("wanted RPC error %d for ID %s; body=%s; decode=%v", code, id, w.Body, err)
	}
}

func TestStreamableHTTPNegotiationAndToolCall(t *testing.T) {
	n := 0
	h := exampleHandler(t, &n)
	for _, protocol := range []string{Protocol20250326, Protocol20250618, Protocol20251125, "unknown-version"} {
		t.Run(protocol, func(t *testing.T) {
			r := postRequest(t.Context(), strings.Replace(initRequest, Protocol20250618, protocol, 1))
			w := invoke(h, r)
			requireCode(t, w, http.StatusOK)
			var response struct {
				ID     string `json:"id"`
				Result struct {
					ProtocolVersion string                     `json:"protocolVersion"`
					Capabilities    map[string]json.RawMessage `json:"capabilities"`
					ServerInfo      implementation             `json:"serverInfo"`
				}
			}
			want := protocol
			if !supportedProtocol(want) {
				want = latestProtocol
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil ||
				response.ID != "init" || response.Result.ProtocolVersion != want ||
				response.Result.ServerInfo.Name == "" || response.Result.Capabilities["tools"] == nil {
				t.Fatalf("bad initialize response: %s (%v)", w.Body, err)
			}
			if w.Header().Get("Mcp-Session-Id") != "" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected state/cache: %v", w.Header())
			}
		})
	}
	w := invoke(h, postRequest(t.Context(), notifyRequest))
	requireCode(t, w, http.StatusAccepted)
	if w.Body.Len() != 0 {
		t.Fatalf("notification received response: %s", w.Body)
	}
	w = invoke(h, postRequest(t.Context(), listRequest))
	requireCode(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"inputSchema":{`) || strings.Contains(w.Body.String(), "synthetic-secret") {
		t.Fatalf("invalid tool catalogue: %s", w.Body)
	}
	for _, protocol := range []string{Protocol20250326, Protocol20250618, Protocol20251125} {
		r := postRequest(t.Context(), callRequest)
		r.Header.Set("MCP-Protocol-Version", protocol)
		w := invoke(h, r)
		requireCode(t, w, http.StatusOK)
		var response struct {
			ID     string     `json:"id"`
			Result ToolResult `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil ||
			response.ID != "42" || len(response.Result.Content) != 1 ||
			response.Result.Content[0].Text != `{"owner":36,"value":7}` ||
			(response.Result.StructuredContent != nil) != (protocol != Protocol20250326) {
			t.Fatalf("bad call response for protocol %s: %s (%v)", protocol, w.Body, err)
		}
	}
	if n != 3 {
		t.Fatalf("calls=%d, want 3", n)
	}
}

func TestMCPRejectsBeforeToolDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, header, value string
		code                int
	}{
		{"missing auth", "Authorization", "", http.StatusUnauthorized},
		{"cookie fallback", "Authorization", "", http.StatusUnauthorized},
		{"invalid scheme", "Authorization", "Basic synthetic-secret", http.StatusUnauthorized},
		{"bad auth", "Authorization", "Bearer rejected", http.StatusUnauthorized},
		{"zero principal", "Authorization", "Bearer empty-principal", http.StatusUnauthorized},
		{"unavailable", "Authorization", "Bearer backend-down", http.StatusServiceUnavailable},
		{"invalid version", "MCP-Protocol-Version", "2013-01-02", http.StatusBadRequest},
		{"untrusted origin", "Origin", "https://not-on-allowlist.invalid", http.StatusForbidden},
		{"opaque origin", "Origin", "null", http.StatusForbidden},
		{"non-JSON body", "Content-Type", "text/plain", http.StatusUnsupportedMediaType},
		{"only SSE", "Accept", "text/event-stream", http.StatusNotAcceptable},
		{"JSON declined", "Accept", "application/json;q=0,*/*", http.StatusNotAcceptable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			h := exampleHandler(t, &n)
			r := postRequest(t.Context(), callRequest)
			if tc.value == "" {
				r.Header.Del(tc.header)
			} else {
				r.Header.Set(tc.header, tc.value)
			}
			if tc.name == "cookie fallback" {
				r.AddCookie(&http.Cookie{Name: "tt_access", Value: "synthetic-cookie"})
			}
			w := invoke(h, r)
			requireCode(t, w, tc.code)
			if n != 0 || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("request reached tool or leaked internal error: %s", w.Body)
			}
			if tc.code == http.StatusUnauthorized && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Bearer ") {
				t.Fatalf("missing Bearer challenge: %v", w.Header())
			}
		})
	}
	n := 0
	h := exampleHandler(t, &n)
	r := postRequest(t.Context(), callRequest)
	r.Header.Add("Authorization", "Bearer synthetic-secret")
	requireCode(t, invoke(h, r), http.StatusUnauthorized)
	r = postRequest(t.Context(), callRequest)
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	requireCode(t, invoke(h, r), http.StatusOK)
	r = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer synthetic-secret")
	requireCode(t, invoke(h, r), http.StatusMethodNotAllowed)
	if n != 1 {
		t.Fatalf("calls=%d, want 1", n)
	}
}

func TestMCPBoundsAndJSONRPCFailures(t *testing.T) {
	n := 0
	h := exampleHandler(t, &n)
	for _, tc := range []struct {
		body, id    string
		httpStatus  int
		jsonRPCCode int
	}{
		{`{"x":"`, "null", http.StatusBadRequest, -32700},
		{`{"jsonrpc":"2.0","id":0,"method":"ping"} {}`, "null", http.StatusBadRequest, -32700},
		{`{"jsonrpc":"2.0","id":0,"method":"ping","method":"tools/list"}`, "null", http.StatusBadRequest, -32600},
		{`{"jsonrpc":"2.0","id":null,"method":"ping"}`, "null", http.StatusBadRequest, -32600},
		{`{"jsonrpc":"2.0","id":0,"method":"invented"}`, "0", http.StatusOK, -32601},
		{`{"jsonrpc":"2.0","id":0,"method":"tools/call","params":{"name":"unknown"}}`, "0", http.StatusOK, -32602},
		{`{"jsonrpc":"2.0","id":0,"method":"tools/call","params":{"name":"example","arguments":[]}}`, "0", http.StatusOK, -32602},
	} {
		w := invoke(h, postRequest(t.Context(), tc.body))
		requireCode(t, w, tc.httpStatus)
		requireRPCError(t, w, tc.jsonRPCCode, tc.id)
	}
	requireCode(t, invoke(h, postRequest(t.Context(), strings.Repeat("x", maxBody+1))), http.StatusRequestEntityTooLarge)
	w := invoke(h, postRequest(t.Context(), `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"example","arguments":{"value":7}}}`))
	requireCode(t, w, http.StatusAccepted)
	if n != 0 || w.Body.Len() != 0 {
		t.Fatal("notification executed a tool")
	}
	w = invoke(h, postRequest(t.Context(), `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"example"}}`))
	requireCode(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"isError":true`) || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("tool failure is not sanitized: %v", w.Body)
	}
	out := marshalRPC(*success(json.RawMessage("1"), strings.Repeat("x", maxResult+1)))
	if len(out) > maxResult || !strings.Contains(string(out), `"code":-32603`) {
		t.Fatal("response size limit not applied")
	}
}

func TestMCPVersionsBatchRules(t *testing.T) {
	n := 0
	h := exampleHandler(t, &n)
	batch := "[" + callRequest + "," + notifyRequest + "," + listRequest + "]"
	r := postRequest(t.Context(), batch)
	r.Header.Set("MCP-Protocol-Version", Protocol20250618)
	requireCode(t, invoke(h, r), http.StatusBadRequest)
	w := invoke(h, postRequest(t.Context(), "["+callRequest+","+initRequest+"]"))
	requireCode(t, w, http.StatusBadRequest)
	if n != 0 {
		t.Fatal("rejected batch invoked tool")
	}
	w = invoke(h, postRequest(t.Context(), batch))
	requireCode(t, w, http.StatusOK)
	var out []rpcResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 2 || n != 1 {
		t.Fatalf("bad legacy batch: %s (%v)", w.Body, err)
	}
	requireCode(t, invoke(h, postRequest(t.Context(), "["+notifyRequest+"]")), http.StatusAccepted)
	requireCode(t, invoke(h, postRequest(t.Context(), "[]")), http.StatusBadRequest)
}

func TestMCPConfigurationAndRateLimit(t *testing.T) {
	if _, err := NewHandler(Config{}); err == nil {
		t.Fatal("nil verifier accepted")
	}
	verifier := func(context.Context, string) (Principal, error) { return Principal{UserID: 1}, nil }
	if _, err := NewHandler(Config{Authenticate: verifier, AllowedOrigins: []string{"*"}}); err == nil {
		t.Fatal("wildcard origin accepted")
	}
	n := 0
	h := exampleHandler(t, &n)
	internal := h.(*handler)
	internal.rate.mu.Lock()
	internal.rate.tokens = 0
	internal.rate.last = time.Now()
	internal.rate.mu.Unlock()
	w := invoke(h, postRequest(t.Context(), callRequest))
	requireCode(t, w, http.StatusOK)
	requireRPCError(t, w, -32000, `"42"`)
	if n != 0 {
		t.Fatal("rate-limited request invoked tool")
	}
}
